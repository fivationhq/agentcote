/// <reference path="../pb_data/types.d.ts" />

// Project history: portfolio (one per project, or per group of repos), portfolio_sources
// (one per repo or folder), portfolio_log and work_days. Owner-only to read; only hooks write.
// Existing hubs get one entry per project, filled from the events and sessions still stored.
migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const rules = { listRule: OWNER_RULE, viewRule: OWNER_RULE, createRule: null, updateRule: null, deleteRule: null };
  const REASONS = ["too_hard", "too_expensive", "waiting", "no_demand", "no_time", "replaced", "other"];

  app.save(new Collection({
    name: "portfolio",
    type: "base",
    fields: [
      { name: "workspace_id", type: "text", required: true },
      { name: "workspace_name", type: "text" },
      { name: "title", type: "text", max: 200 },
      { name: "state", type: "select", required: true, maxSelect: 1, values: ["active", "paused", "dropped", "done", "hidden"] },
      { name: "state_at", type: "date" },
      { name: "reason", type: "select", maxSelect: 1, values: REASONS },
      { name: "note", type: "text", max: 500 },
      { name: "started_on", type: "text", max: 10 },
      { name: "ask_after", type: "date" },
      { name: "proposal", type: "json" },
    ],
    indexes: ["CREATE INDEX idx_portfolio_workspace ON portfolio (workspace_id)"],
    ...rules,
  }));
  const itemCol = app.findCollectionByNameOrId("portfolio");

  app.save(new Collection({
    name: "portfolio_sources",
    type: "base",
    fields: [
      { name: "item", type: "relation", required: true, collectionId: itemCol.id, maxSelect: 1, cascadeDelete: true },
      { name: "workspace_id", type: "text", required: true },
      { name: "key", type: "text", required: true },
      { name: "title", type: "text", max: 200 },
      { name: "started_on", type: "text", max: 10 },
      { name: "started_estimated", type: "bool" },
      { name: "last_work_at", type: "date" },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_portfolio_sources_key ON portfolio_sources (workspace_id, key)",
      "CREATE INDEX idx_portfolio_sources_item ON portfolio_sources (item)",
    ],
    ...rules,
  }));
  const sourceCol = app.findCollectionByNameOrId("portfolio_sources");

  app.save(new Collection({
    name: "portfolio_log",
    type: "base",
    fields: [
      { name: "item", type: "relation", required: true, collectionId: itemCol.id, maxSelect: 1, cascadeDelete: true },
      { name: "type", type: "select", required: true, maxSelect: 1, values: ["started", "paused", "dropped", "done", "revived", "hidden", "joined", "split"] },
      { name: "reason", type: "select", maxSelect: 1, values: REASONS },
      { name: "note", type: "text", max: 500 },
      { name: "source", type: "select", required: true, maxSelect: 1, values: ["owner", "session", "hub"] },
      { name: "at", type: "date" },
    ],
    indexes: ["CREATE INDEX idx_portfolio_log_item ON portfolio_log (item)"],
    ...rules,
  }));

  app.save(new Collection({
    name: "work_days",
    type: "base",
    fields: [
      { name: "source", type: "relation", required: true, collectionId: sourceCol.id, maxSelect: 1, cascadeDelete: true },
      { name: "day", type: "text", required: true, max: 10 },
    ],
    indexes: ["CREATE UNIQUE INDEX idx_work_days_pair ON work_days (source, day)"],
    ...rules,
  }));

  // Existing projects. The entry and its source reuse the project's id, which keeps the SQL simple.
  const run = (sql) => app.db().newQuery(sql).execute();
  run(`INSERT INTO portfolio (id, workspace_id, workspace_name, state)
       SELECT p.id, p.workspace, COALESCE(w.name, ''), 'active'
       FROM projects p LEFT JOIN workspaces w ON w.id = p.workspace`);
  run(`INSERT INTO portfolio_sources (id, item, workspace_id, key)
       SELECT id, id, workspace, key FROM projects`);
  run(`INSERT INTO work_days (source, day)
       SELECT DISTINCT s.project, substr(e.at, 1, 10)
       FROM events e JOIN sessions s ON s.id = e.session
       JOIN portfolio_sources ps ON ps.id = s.project
       WHERE e.at != '' AND e.type IN ('turn.end', 'status', 'question', 'permission.request')`);
  // No stored work: the start stays unknown, and the last session activity stands in for the last work.
  run(`UPDATE portfolio_sources SET last_work_at = x.last
       FROM (SELECT project, MAX(last_event_at) AS last FROM sessions GROUP BY project) x
       WHERE x.project = portfolio_sources.id`);
  run(`UPDATE portfolio_sources SET started_on = substr(x.first, 1, 10), started_estimated = TRUE, last_work_at = x.last
       FROM (SELECT s.project, MIN(e.at) AS first, MAX(e.at) AS last
             FROM events e JOIN sessions s ON s.id = e.session
             WHERE e.at != '' AND e.type IN ('turn.end', 'status', 'question', 'permission.request')
             GROUP BY s.project) x
       WHERE x.project = portfolio_sources.id`);
  run(`UPDATE portfolio SET state_at = (SELECT last_work_at FROM portfolio_sources WHERE id = portfolio.id)`);
}, (app) => {
  for (const name of ["work_days", "portfolio_log", "portfolio_sources", "portfolio"]) {
    try {
      app.delete(app.findCollectionByNameOrId(name));
    } catch (_) {
      // ignore
    }
  }
});
