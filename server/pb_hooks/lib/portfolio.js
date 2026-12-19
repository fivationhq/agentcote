// Project history: what happened to each project, kept apart from sessions and events so it
// survives retention and deletion. A portfolio entry groups one or more sources (repos or folders).

const WORK_TYPES = ["turn.end", "status", "question", "permission.request"];
const DAY_MS = 24 * 60 * 60 * 1000;
const QUIET_DAYS = 30;

// PocketBase stores dates as "2026-01-02 10:00:00.000Z", which also sort as text.
function iso(ms) {
  return new Date(ms).toISOString().replace("T", " ");
}

function nowISO() {
  return iso(Date.now());
}

function toMs(s) {
  return s ? new Date(String(s).replace(" ", "T")).getTime() : 0;
}

function lastSegment(key) {
  const cleaned = String(key).replace(/^path:/, "").replace(/\/+$/, "");
  const parts = cleaned.split("/").filter(Boolean);
  return parts.length > 0 ? parts[parts.length - 1] : cleaned;
}

function all(app, collection, sort) {
  return app.findRecordsByFilter(collection, "id != ''", sort || "", 0, 0) || [];
}

function readProposal(rec) {
  try {
    const p = JSON.parse(rec.getString("proposal") || "null");
    return p && p.state ? p : null;
  } catch (_) {
    return null;
  }
}

function findSource(app, workspaceID, key) {
  const r = app.findRecordsByFilter("portfolio_sources", "workspace_id = {:ws} && key = {:key}", "", 1, 0, { ws: workspaceID, key: key }) || [];
  return r.length > 0 ? r[0] : null;
}

function addLog(app, itemID, type, source, reason, note) {
  const rec = new Record(app.findCollectionByNameOrId("portfolio_log"));
  rec.set("item", itemID);
  rec.set("type", type);
  rec.set("source", source);
  rec.set("reason", reason || "");
  rec.set("note", note || "");
  rec.set("at", nowISO());
  app.save(rec);
}

// Every new project gets an entry of its own. A repo that comes back after its project was
// deleted with its history kept already has a source, so it is not counted twice.
function attachProject(app, projectRec) {
  const wsID = projectRec.getString("workspace");
  const key = projectRec.getString("key");
  if (findSource(app, wsID, key)) return;

  const now = nowISO();
  let wsName = "";
  try {
    wsName = app.findRecordById("workspaces", wsID).getString("name");
  } catch (_) {
    // no workspace name
  }
  const item = new Record(app.findCollectionByNameOrId("portfolio"));
  item.set("workspace_id", wsID);
  item.set("workspace_name", wsName);
  item.set("state", "active");
  item.set("state_at", now);
  app.save(item);

  const src = new Record(app.findCollectionByNameOrId("portfolio_sources"));
  src.set("item", item.id);
  src.set("workspace_id", wsID);
  src.set("key", key);
  src.set("started_on", now.slice(0, 10));
  app.save(src);
  addLog(app, item.id, "started", "hub");
}

function recordWork(app, workspaceID, key, evType) {
  if (!WORK_TYPES.includes(evType)) return;
  const src = findSource(app, workspaceID, key);
  if (!src) return;
  const now = nowISO();
  src.set("last_work_at", now);
  app.save(src);
  app.db()
    .newQuery("INSERT OR IGNORE INTO work_days (source, day) VALUES ({:source}, {:day})")
    .bind({ source: src.id, day: now.slice(0, 10) })
    .execute();
}

// The one question to ask the owner about a project, or "".
function askFor(item, nowMs) {
  if (item.state === "hidden" || !item.repos.some((r) => !r.deleted)) return "";
  if (item.proposal) return "proposal";
  const askAfter = toMs(item.ask_after);
  if (item.state === "active") {
    if (askAfter > nowMs) return "";
    if (item.quiet) return "quiet";
    return item.repos.every((r) => r.deleted || r.archived) ? "archived" : "";
  }
  if (item.state === "paused" || item.state === "dropped") {
    return toMs(item.last_work_at) > Math.max(toMs(item.state_at) + DAY_MS, askAfter) ? "revive" : "";
  }
  return "";
}

// ponytail: loads every entry on each call; page it if hubs reach thousands of projects.
function loadItems(app, nowMs) {
  const wsNames = {};
  for (const w of all(app, "workspaces")) wsNames[w.id] = w.getString("name");
  const projects = {};
  for (const p of all(app, "projects")) projects[p.getString("workspace") + "|" + p.getString("key")] = p;

  const byItem = {};
  const items = all(app, "portfolio").map((r) => {
    const item = {
      id: r.id,
      title: r.getString("title"),
      workspace_id: r.getString("workspace_id"),
      workspace: wsNames[r.getString("workspace_id")] || r.getString("workspace_name"),
      state: r.getString("state"),
      state_at: r.getString("state_at"),
      reason: r.getString("reason"),
      note: r.getString("note"),
      started_on: r.getString("started_on"),
      started_estimated: false,
      work_days: 0,
      first_day: "",
      last_day: "",
      last_work_at: "",
      ask_after: r.getString("ask_after"),
      proposal: readProposal(r),
      repos: [],
      log: [],
    };
    byItem[r.id] = item;
    return item;
  });

  for (const s of all(app, "portfolio_sources")) {
    const item = byItem[s.getString("item")];
    if (!item) continue;
    const key = s.getString("key");
    const p = projects[s.getString("workspace_id") + "|" + key];
    item.repos.push({
      key: key,
      title: (p ? p.getString("title") : s.getString("title")) || lastSegment(key),
      project_id: p ? p.id : "",
      archived: p ? p.getBool("archived") : false,
      deleted: !p,
      started_on: s.getString("started_on"),
      started_estimated: s.getBool("started_estimated"),
    });
    if (s.getString("last_work_at") > item.last_work_at) item.last_work_at = s.getString("last_work_at");
  }

  for (const l of all(app, "portfolio_log", "-at")) {
    const item = byItem[l.getString("item")];
    if (!item) continue;
    item.log.push({ type: l.getString("type"), reason: l.getString("reason"), note: l.getString("note"), source: l.getString("source"), at: l.getString("at") });
  }

  const dayRows = arrayOf(new DynamicModel({ item: "", n: 0, first: "", last: "" }));
  app.db()
    .newQuery("SELECT s.item AS item, COUNT(DISTINCT d.day) AS n, MIN(d.day) AS first, MAX(d.day) AS last FROM work_days d JOIN portfolio_sources s ON s.id = d.source GROUP BY s.item")
    .all(dayRows);
  for (const d of dayRows) {
    const item = byItem[d.item];
    if (!item) continue;
    item.work_days = d.n;
    item.first_day = d.first;
    item.last_day = d.last;
  }

  for (const item of items) {
    // Repos with an unknown start sort last.
    item.repos.sort((a, b) => ((a.started_on || "9999") + a.key < (b.started_on || "9999") + b.key ? -1 : 1));
    const firstRepo = item.repos[0];
    if (!item.title && firstRepo) item.title = firstRepo.title;
    if (!item.started_on && firstRepo) {
      item.started_on = firstRepo.started_on;
      item.started_estimated = firstRepo.started_estimated;
    }
    item.quiet_days = item.last_work_at ? Math.floor((nowMs - toMs(item.last_work_at)) / DAY_MS) : null;
    item.quiet = item.state === "active" && nowMs - Math.max(toMs(item.last_work_at), toMs(item.state_at)) >= QUIET_DAYS * DAY_MS;
    item.ask = askFor(item, nowMs);
  }
  return items;
}

function buildPortfolio(app, year, nowMs) {
  const items = loadItems(app, nowMs).sort((a, b) => (a.started_on === b.started_on ? (a.title < b.title ? -1 : 1) : a.started_on < b.started_on ? 1 : -1));
  const counts = { started: 0, done: 0, active: 0, quiet: 0, paused: 0, dropped: 0 };
  const years = {};
  years[iso(nowMs).slice(0, 4)] = true;
  let unknownStart = 0;
  for (const item of items) {
    if (item.started_on) years[item.started_on.slice(0, 4)] = true;
    if (item.state === "hidden") continue;
    if (!item.started_on) {
      unknownStart++;
      continue;
    }
    if (year && item.started_on.slice(0, 4) !== year) continue;
    counts.started++;
    counts[item.quiet ? "quiet" : item.state]++;
  }
  return {
    year: year,
    years: Object.keys(years).sort().reverse(),
    counts: counts,
    unknown_start: unknownStart,
    needs_answer: items.filter((i) => i.ask),
    stopped: items.filter((i) => i.state === "paused" || i.state === "dropped").sort((a, b) => (a.state_at < b.state_at ? 1 : -1)),
    projects: items.filter((i) => !year || i.started_on.slice(0, 4) === year),
  };
}

// Raw rows for the owner's JSON export. Not capped: this is the only copy of the history.
function exportRows(app) {
  const out = {};
  for (const name of ["portfolio", "portfolio_sources", "portfolio_log", "work_days"]) {
    out[name] = all(app, name).map((r) => r.publicExport());
  }
  return out;
}

module.exports = { attachProject, recordWork, buildPortfolio, exportRows };
