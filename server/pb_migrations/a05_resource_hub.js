/// <reference path="../pb_data/types.d.ts" />

// Stage 1 resource inventory: owner-only collections resources, resource_access,
// machine_policy, hub_policy (seeded: manual, not paused) and nodes.installation.
migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const rules = {
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  };

  const nodes = app.findCollectionByNameOrId("nodes");
  if (!nodes.fields.getByName("installation")) {
    nodes.fields.add(new TextField({ name: "installation", max: 64 }));
    app.save(nodes);
  }

  const resources = new Collection({
    name: "resources",
    type: "base",
    fields: [
      { name: "key", type: "text", required: true },
      { name: "kind", type: "select", maxSelect: 1, values: ["hardware", "local_model", "cloud_cli", "api", "plan", "credit"] },
      { name: "scope", type: "select", maxSelect: 1, values: ["machine", "account", "node"] },
      { name: "installation", type: "text" },
      { name: "label", type: "text" },
      { name: "name", type: "text" },
      { name: "details", type: "json" },
      { name: "limit_text", type: "text" },
      { name: "credits", type: "text" },
      { name: "remaining_pct", type: "number" },
      { name: "remaining_known", type: "bool" },
      { name: "reset_at", type: "date" },
      { name: "status", type: "select", maxSelect: 1, values: ["available", "in_use", "exhausted", "unknown"] },
      { name: "value_source", type: "select", maxSelect: 1, values: ["reported", "owner"] },
      { name: "value_updated_at", type: "date" },
      { name: "value_updated_by", type: "text" },
      { name: "refresh_interval_min", type: "number" },
      { name: "hub_approval", type: "select", maxSelect: 1, values: ["inherit", "auto", "manual"] },
      { name: "first_seen", type: "date" },
      { name: "last_seen", type: "date" },
      { name: "archived", type: "bool" },
    ],
    indexes: ["CREATE UNIQUE INDEX idx_resources_key ON resources (key)"],
    ...rules,
  });
  app.save(resources);

  // Self-relation needs the collection's own id, so add it after the first save.
  const saved = app.findCollectionByNameOrId("resources");
  saved.fields.add(new RelationField({ name: "merged_into", collectionId: saved.id, maxSelect: 1, cascadeDelete: false }));
  saved.fields.getByName("hub_approval").defaultValue = "inherit";
  app.save(saved);

  app.save(new Collection({
    name: "resource_access",
    type: "base",
    fields: [
      { name: "resource", type: "relation", required: true, collectionId: saved.id, maxSelect: 1, cascadeDelete: true },
      { name: "node", type: "relation", required: true, collectionId: nodes.id, maxSelect: 1, cascadeDelete: true },
      { name: "last_reported", type: "date" },
    ],
    indexes: ["CREATE UNIQUE INDEX idx_resource_access_pair ON resource_access (resource, node)"],
    ...rules,
  }));

  app.save(new Collection({
    name: "machine_policy",
    type: "base",
    fields: [
      { name: "installation", type: "text", required: true },
      { name: "label", type: "text" },
      { name: "collab_ceiling", type: "select", maxSelect: 1, values: ["off", "info", "act"] },
      { name: "remote_collab_change", type: "select", maxSelect: 1, values: ["never", "confirm", "direct"] },
      { name: "auto_allowed", type: "json" },
      { name: "require_signed", type: "bool" },
      { name: "rules", type: "json" },
      { name: "reported_at", type: "date" },
    ],
    indexes: ["CREATE UNIQUE INDEX idx_machine_policy_installation ON machine_policy (installation)"],
    ...rules,
  }));

  const hubPolicy = new Collection({
    name: "hub_policy",
    type: "base",
    fields: [
      { name: "default_mode", type: "select", maxSelect: 1, values: ["manual", "auto"] },
      { name: "paused", type: "bool" },
    ],
    ...rules,
  });
  app.save(hubPolicy);
  const seed = new Record(app.findCollectionByNameOrId("hub_policy"));
  seed.set("default_mode", "manual");
  seed.set("paused", false);
  app.save(seed);
}, (app) => {
  for (const name of ["resource_access", "machine_policy", "hub_policy", "resources"]) {
    try {
      app.delete(app.findCollectionByNameOrId(name));
    } catch (_) {
      // ignore
    }
  }
  try {
    const nodes = app.findCollectionByNameOrId("nodes");
    nodes.fields.removeByName("installation");
    app.save(nodes);
  } catch (_) {
    // ignore
  }
});
