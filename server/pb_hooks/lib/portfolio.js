// Project history: what happened to each project, kept apart from sessions and events so it
// survives retention and deletion. A portfolio entry groups one or more sources (repos or folders).

const WORK_TYPES = ["turn.end", "status", "question", "permission.request"];

function nowISO() {
  return new Date().toISOString().replace("T", " ");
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

module.exports = { attachProject, recordWork };
