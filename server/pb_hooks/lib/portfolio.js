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

// Runs fn, and only logs a failure: history must never stop an event, a question or a new project.
function guarded(app, what, fn) {
  try {
    fn();
  } catch (err) {
    app.logger().error("project history: " + what + " failed", "error", String(err));
  }
}

function recordWork(app, projectRec, evType) {
  if (!WORK_TYPES.includes(evType)) return;
  attachProject(app, projectRec); // only creates an entry if an earlier failure left none
  const src = findSource(app, projectRec.getString("workspace"), projectRec.getString("key"));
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

const STATES = ["active", "paused", "dropped", "done", "hidden"];
const PROPOSABLE = ["paused", "dropped", "done"];
const REASONS = ["too_hard", "too_expensive", "waiting", "no_demand", "no_time", "replaced", "other"];

const fail = (status, error) => ({ status: status, body: { error: error } });
const OK = { status: 200, body: { ok: true } };
const text = (v, max) => String(v === undefined || v === null ? "" : v).trim().slice(0, max);
const needsReason = (state) => state === "paused" || state === "dropped";

function findItem(app, id) {
  try {
    return app.findRecordById("portfolio", String(id || ""));
  } catch (_) {
    return null;
  }
}

function sourcesOf(app, itemID) {
  return app.findRecordsByFilter("portfolio_sources", "item = {:id}", "", 0, 0, { id: itemID }) || [];
}

function projectOf(app, source) {
  const r = app.findRecordsByFilter("projects", "workspace = {:ws} && key = {:key}", "", 1, 0, {
    ws: source.getString("workspace_id"),
    key: source.getString("key"),
  }) || [];
  return r.length > 0 ? r[0] : null;
}

// The entry's projects that still exist on the hub.
function liveProjects(app, itemID) {
  return sourcesOf(app, itemID).map((s) => projectOf(app, s)).filter(Boolean);
}

function setState(app, item, next) {
  const reason = needsReason(next.state) ? next.reason : "";
  item.set("state", next.state);
  item.set("state_at", nowISO());
  item.set("reason", reason);
  item.set("note", next.note);
  item.set("ask_after", "");
  item.set("proposal", null);
  app.save(item);
  addLog(app, item.id, next.state === "active" ? "revived" : next.state, next.source, reason, next.note);
  if (next.state !== "active") return;
  // The hub ignores events for archived projects, so reviving has to unarchive them.
  for (const p of liveProjects(app, item.id)) {
    if (!p.getBool("archived")) continue;
    p.set("archived", false);
    app.save(p);
  }
}

// Owner: set a state, continue, or answer a session's proposal.
function changeState(app, util, body) {
  const item = findItem(app, body.id);
  if (!item) return fail(404, "not_found");
  const current = item.getString("state");
  const proposal = readProposal(item);
  const next = { state: String(body.state || ""), reason: String(body.reason || ""), note: text(body.note, 500), source: "owner" };

  if (body.action === "continue") {
    if (current !== "active") return fail(400, "invalid_state");
    item.set("ask_after", iso(Date.now() + QUIET_DAYS * DAY_MS));
    app.save(item);
    return OK;
  }
  // The owner answers the proposal they saw; a newer one needs a new look.
  if (body.action === "confirm" && (!proposal || proposal.at !== body.proposal_at)) return fail(409, "proposal_changed");
  if (body.action === "dismiss") {
    if (body.proposal_at && (!proposal || proposal.at !== body.proposal_at)) return fail(409, "proposal_changed");
    if (proposal && !body.proposal_at) return fail(409, "proposal_changed");
    if (proposal) item.set("proposal", null);
    else item.set("ask_after", iso(Date.now() + DAY_MS));
    app.save(item);
    return OK;
  }
  if (body.action === "confirm") {
    next.state = proposal.state;
    next.reason = next.reason || proposal.reason || "";
    if (body.note === undefined) next.note = proposal.note || "";
    next.source = "session";
  } else if (body.action !== "set") {
    return fail(400, "invalid_action");
  }

  if (!STATES.includes(next.state) || (next.state === "active" && current === "active")) return fail(400, "invalid_state");
  if (next.reason && !REASONS.includes(next.reason)) return fail(400, "invalid_reason");
  if (needsReason(next.state) && !next.reason) return fail(400, "reason_required");
  if (util.hasSecretPattern(next.note)) return fail(400, "secret_rejected");
  if (next.state === "active" && liveProjects(app, item.id).length === 0) return fail(409, "no_repo");
  setState(app, item, next);
  return OK;
}

function validDay(s) {
  const d = new Date(s + "T00:00:00Z");
  return /^\d{4}-\d{2}-\d{2}$/.test(s) && !isNaN(d.getTime()) && d.toISOString().slice(0, 10) === s && s <= nowISO().slice(0, 10);
}

// Owner: title, start date, note. An empty title or start date goes back to the automatic one.
function editItem(app, util, body) {
  const item = findItem(app, body.id);
  if (!item) return fail(404, "not_found");
  if (util.hasSecretPattern([body.title, body.note])) return fail(400, "secret_rejected");
  if (body.title !== undefined) {
    const title = text(body.title, 200);
    if (!title && liveProjects(app, item.id).length === 0) return fail(400, "title_required");
    item.set("title", title);
  }
  if (body.started_on !== undefined) {
    const day = text(body.started_on, 20);
    if (day && !validDay(day)) return fail(400, "invalid_date");
    item.set("started_on", day);
  }
  if (body.note !== undefined) item.set("note", text(body.note, 500));
  app.save(item);
  return OK;
}

// Node: suggest a state for one of its workspace's projects. Never changes the state.
function propose(app, util, node, body) {
  const state = String(body.state || "");
  const reason = String(body.reason || "");
  const note = text(body.note, 500);
  if (!PROPOSABLE.includes(state)) return fail(400, "invalid_state");
  if (reason && !REASONS.includes(reason)) return fail(400, "invalid_reason");
  if (util.hasSecretPattern(note)) return fail(400, "secret_rejected");
  const src = findSource(app, node.getString("workspace"), String(body.project_key || "").trim());
  if (!src || !projectOf(app, src)) return fail(404, "project_not_found");
  const item = app.findRecordById("portfolio", src.getString("item"));
  item.set("proposal", { state: state, reason: reason, note: note, machine: node.getString("machine"), at: nowISO(), key: src.getString("key") });
  app.save(item);
  return OK;
}

// An active entry needs a repo on the hub; without one it would ask about itself forever.
function settle(app, item) {
  if (item.getString("state") !== "active" || liveProjects(app, item.id).length > 0) return;
  setState(app, item, { state: "dropped", reason: "other", note: item.getString("note"), source: "hub" });
}

// A repo that leaves an entry takes its suggestion with it, and its title if the entry showed that.
// Returns the suggestion, or null.
function detach(item, key, title) {
  if (item.getString("title") === (title || lastSegment(key))) item.set("title", "");
  const proposal = readProposal(item);
  if (!proposal || proposal.key !== key) return null;
  item.set("proposal", null);
  return proposal;
}

// Owner: count two entries as one project. Only history moves; projects, rooms, claims and
// isolation are never touched, so no session can see more than before.
function join(app, util, body) {
  const into = findItem(app, body.into);
  const from = findItem(app, body.from);
  if (!into || !from) return fail(404, "not_found");
  if (into.id === from.id) return fail(400, "same_project");
  if (into.getString("workspace_id") !== from.getString("workspace_id")) return fail(409, "different_workspace");

  const shown = loadItems(app, Date.now()).find((i) => i.id === into.id);
  into.set("title", util.hasSecretPattern(shown.title) ? "" : shown.title);
  const ownStart = from.getString("started_on");
  if (ownStart && !into.getString("started_on")) {
    into.set("started_on", shown.started_on && shown.started_on < ownStart ? shown.started_on : ownStart);
  }
  app.save(into);
  for (const name of ["portfolio_sources", "portfolio_log"]) {
    for (const r of app.findRecordsByFilter(name, "item = {:id}", "", 0, 0, { id: from.id }) || []) {
      r.set("item", into.id);
      app.save(r);
    }
  }
  app.delete(from);
  addLog(app, into.id, "joined", "owner");
  settle(app, into);
  return OK;
}

// Owner: give one repo its own entry again, with its own start date and work days.
function split(app, body) {
  const item = findItem(app, body.id);
  if (!item) return fail(404, "not_found");
  const sources = sourcesOf(app, item.id);
  const src = sources.find((s) => s.getString("key") === String(body.key || ""));
  if (!src) return fail(404, "not_found");
  if (sources.length < 2) return fail(409, "only_repo");

  const own = new Record(app.findCollectionByNameOrId("portfolio"));
  for (const f of ["workspace_id", "workspace_name", "state", "state_at", "reason"]) own.set(f, item.getString(f));
  const proj = projectOf(app, src);
  own.set("proposal", detach(item, src.getString("key"), (proj || src).getString("title")));
  app.save(item);
  app.save(own);
  src.set("item", own.id);
  app.save(src);
  for (const i of [item, own]) {
    addLog(app, i.id, "split", "owner");
    settle(app, i);
  }
  return { status: 200, body: { ok: true, id: own.id } };
}

// Call after the project row is gone, in the same transaction.
function projectDeleted(app, util, workspaceID, key, title, keep) {
  const src = findSource(app, workspaceID, key);
  if (!src) return;
  const item = app.findRecordById("portfolio", src.getString("item"));
  if (keep) {
    const proposal = readProposal(item);
    if (proposal && proposal.key === key) item.set("proposal", null);
    src.set("title", title && !util.hasSecretPattern(title) ? title : lastSegment(key));
    app.save(src);
  } else if (sourcesOf(app, item.id).length > 1) {
    detach(item, key, title);
    app.delete(src);
  } else {
    app.delete(item);
    return;
  }
  app.save(item);
  settle(app, item);
}

// Call after the workspace's projects are gone, in the same transaction.
function workspaceDeleted(app, workspaceID, name, keep) {
  for (const item of app.findRecordsByFilter("portfolio", "workspace_id = {:ws}", "", 0, 0, { ws: workspaceID }) || []) {
    if (keep) {
      item.set("workspace_name", name);
      app.save(item);
    } else {
      app.delete(item);
    }
  }
}

// Owner: remove an entry whose repos are all gone from the hub.
function erase(app, body) {
  const item = findItem(app, body.id);
  if (!item) return fail(404, "not_found");
  if (liveProjects(app, item.id).length > 0) return fail(409, "has_repo");
  app.delete(item);
  return OK;
}

module.exports = {
  guarded,
  attachProject,
  recordWork,
  buildPortfolio,
  exportRows,
  changeState,
  editItem,
  propose,
  join,
  split,
  projectDeleted,
  workspaceDeleted,
  erase,
};
