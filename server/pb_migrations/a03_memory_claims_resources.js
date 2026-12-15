/// <reference path="../pb_data/types.d.ts" />

// v1.2.0-beta.1 schema:
// - room_messages: action_status, claimed_by_session, claimed_by_label, and
//   domain-separated cote-room-sig-v1 approval signature fields
// - workspace_memory: curated workspace decisions/contracts/gotchas/rules with verified_body_hash
// - claims: advisory TTL locks keyed on UNIQUE(project, resource)
// - node_resources: non-secret hardware, local LLMs, cloud CLIs, API presence,
//   session-memory items, and subscription quotas/reset times (UNIQUE(node))
// All new collections strictly enforce OWNER_RULE on list/view/create/update/delete.
migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';

  const workspaces = app.findCollectionByNameOrId("workspaces");
  const projects = app.findCollectionByNameOrId("projects");
  const nodes = app.findCollectionByNameOrId("nodes");
  const sessions = app.findCollectionByNameOrId("sessions");
  const roomMessages = app.findCollectionByNameOrId("room_messages");

  // 1. Extend room_messages with action lifecycle + cote-room-sig-v1 approval fields
  if (!roomMessages.fields.getByName("action_status")) {
    roomMessages.fields.add(
      new SelectField({
        name: "action_status",
        maxSelect: 1,
        values: ["open", "claimed", "done", "cancelled"],
      })
    );
  }
  if (!roomMessages.fields.getByName("claimed_by_session")) {
    roomMessages.fields.add(
      new RelationField({
        name: "claimed_by_session",
        collectionId: sessions.id,
        maxSelect: 1,
        cascadeDelete: false,
      })
    );
  }
  if (!roomMessages.fields.getByName("claimed_by_label")) {
    roomMessages.fields.add(new TextField({ name: "claimed_by_label", max: 120 }));
  }
  if (!roomMessages.fields.getByName("sig_version")) {
    roomMessages.fields.add(new TextField({ name: "sig_version", max: 24 }));
  }
  if (!roomMessages.fields.getByName("sig_key_id")) {
    roomMessages.fields.add(new TextField({ name: "sig_key_id", max: 32 }));
  }
  if (!roomMessages.fields.getByName("sig_nonce")) {
    roomMessages.fields.add(new TextField({ name: "sig_nonce", max: 64 }));
  }
  if (!roomMessages.fields.getByName("sig_at")) {
    roomMessages.fields.add(new NumberField({ name: "sig_at", onlyInt: true }));
  }
  if (!roomMessages.fields.getByName("sig_expires")) {
    roomMessages.fields.add(new NumberField({ name: "sig_expires", onlyInt: true }));
  }
  if (!roomMessages.fields.getByName("signature")) {
    roomMessages.fields.add(new TextField({ name: "signature", max: 128 }));
  }
  app.save(roomMessages);

  // 2. workspace_memory
  const workspaceMemory = new Collection({
    name: "workspace_memory",
    type: "base",
    fields: [
      {
        name: "workspace",
        type: "relation",
        required: true,
        collectionId: workspaces.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      { name: "key", type: "text", required: true, max: 80 },
      {
        name: "category",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["decision", "contract", "gotcha", "rule"],
      },
      { name: "body", type: "text", required: true, max: 2000 },
      {
        name: "source_project",
        type: "relation",
        collectionId: projects.id,
        maxSelect: 1,
        cascadeDelete: false,
      },
      { name: "verified", type: "bool" },
      { name: "verified_body_hash", type: "text", max: 64 },
      {
        name: "status",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["proposed", "published", "archived"],
      },
      { name: "updated_at", type: "date" },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_workspace_memory_ws_key ON workspace_memory (workspace, key)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(workspaceMemory);

  // 3. claims (advisory TTL locks keyed on project + resource)
  const claims = new Collection({
    name: "claims",
    type: "base",
    fields: [
      {
        name: "workspace",
        type: "relation",
        required: true,
        collectionId: workspaces.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      {
        name: "project",
        type: "relation",
        required: true,
        collectionId: projects.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      {
        name: "session",
        type: "relation",
        required: true,
        collectionId: sessions.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      { name: "resource", type: "text", required: true, max: 200 },
      { name: "note", type: "text", max: 300 },
      { name: "holder_label", type: "text", max: 120 },
      { name: "expires_at", type: "date", required: true },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_claims_project_resource ON claims (project, resource)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(claims);

  // 4. node_resources (non-secret hardware, local models, cloud CLIs, API presence, session items, quotas)
  const nodeResources = new Collection({
    name: "node_resources",
    type: "base",
    fields: [
      {
        name: "node",
        type: "relation",
        required: true,
        collectionId: nodes.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      {
        name: "workspace",
        type: "relation",
        required: true,
        collectionId: workspaces.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      { name: "share_with_peers", type: "bool" },
      { name: "hardware", type: "json" },
      { name: "local_models", type: "json" },
      { name: "cloud_tools", type: "json" },
      { name: "api_access", type: "json" },
      { name: "session_items", type: "json" },
      { name: "quotas", type: "json" },
      { name: "reported_at", type: "date" },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_node_resources_node ON node_resources (node)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(nodeResources);
}, (app) => {
  for (const name of ["node_resources", "claims", "workspace_memory"]) {
    try {
      const col = app.findCollectionByNameOrId(name);
      app.delete(col);
    } catch (_) {
      // ignore
    }
  }
  try {
    const rm = app.findCollectionByNameOrId("room_messages");
    for (const f of [
      "action_status",
      "claimed_by_session",
      "claimed_by_label",
      "sig_version",
      "sig_key_id",
      "sig_nonce",
      "sig_at",
      "sig_expires",
      "signature",
    ]) {
      if (rm.fields.getByName(f)) {
        rm.fields.removeByName(f);
      }
    }
    app.save(rm);
  } catch (_) {
    // ignore
  }
});
