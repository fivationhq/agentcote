/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';

  // 1. Extend nodes with label, mode_cap, cli_version
  const nodes = app.findCollectionByNameOrId("nodes");
  if (!nodes.fields.getByName("label")) {
    nodes.fields.add(
      new TextField({
        name: "label",
        max: 100,
      })
    );
  }
  if (!nodes.fields.getByName("mode_cap")) {
    nodes.fields.add(
      new TextField({
        name: "mode_cap",
        max: 20,
      })
    );
  }
  if (!nodes.fields.getByName("cli_version")) {
    nodes.fields.add(
      new TextField({
        name: "cli_version",
        max: 40,
      })
    );
  }
  app.save(nodes);

  // 2. Extend projects with pinned, links, tags
  const projects = app.findCollectionByNameOrId("projects");
  if (!projects.fields.getByName("pinned")) {
    projects.fields.add(
      new BoolField({
        name: "pinned",
      })
    );
  }
  if (!projects.fields.getByName("links")) {
    projects.fields.add(
      new JSONField({
        name: "links",
      })
    );
  }
  if (!projects.fields.getByName("tags")) {
    projects.fields.add(
      new JSONField({
        name: "tags",
      })
    );
  }
  app.save(projects);

  // 3. Create alert_webhooks (owner-only CRUD; nodes NEVER see webhook URLs)
  const workspaces = app.findCollectionByNameOrId("workspaces");
  const alertWebhooks = new Collection({
    name: "alert_webhooks",
    type: "base",
    fields: [
      { name: "name", type: "text", required: true, max: 100 },
      {
        name: "workspace",
        type: "relation",
        collectionId: workspaces.id,
        maxSelect: 1,
      },
      {
        name: "kind",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["generic", "slack", "discord", "ntfy"],
      },
      { name: "url", type: "text", required: true, max: 500 },
      { name: "events", type: "json" },
      { name: "enabled", type: "bool" },
      { name: "last_status", type: "text", max: 100 },
      { name: "last_sent_at", type: "date" },
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(alertWebhooks);

  // 4. Create audit_logs (owner read-only; hooks/superuser write only)
  const auditLogs = new Collection({
    name: "audit_logs",
    type: "base",
    fields: [
      { name: "action", type: "text", required: true, max: 60 },
      { name: "actor", type: "text", max: 100 },
      { name: "target", type: "text", max: 120 },
      { name: "detail", type: "text", max: 300 },
      { name: "at", type: "date" },
    ],
    indexes: [
      "CREATE INDEX idx_audit_logs_at ON audit_logs (at)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: null,
    updateRule: null,
    deleteRule: null,
  });
  app.save(auditLogs);
}, (app) => {
  for (const name of ["audit_logs", "alert_webhooks"]) {
    try {
      const col = app.findCollectionByNameOrId(name);
      app.delete(col);
    } catch (_) {
      // ignore if already removed
    }
  }
  try {
    const projects = app.findCollectionByNameOrId("projects");
    projects.fields.removeByName("pinned");
    projects.fields.removeByName("links");
    projects.fields.removeByName("tags");
    app.save(projects);
  } catch (_) {
    // ignore
  }
  try {
    const nodes = app.findCollectionByNameOrId("nodes");
    nodes.fields.removeByName("label");
    nodes.fields.removeByName("mode_cap");
    nodes.fields.removeByName("cli_version");
    app.save(nodes);
  } catch (_) {
    // ignore
  }
});
