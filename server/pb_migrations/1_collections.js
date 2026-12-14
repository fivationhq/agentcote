/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const NODE_ACTIVE = '@request.auth.collectionName = "nodes" && @request.auth.revoked = false';

  // 1. users (existing system auth collection)
  const users = app.findCollectionByNameOrId("users");
  users.listRule = 'id = @request.auth.id && @request.auth.collectionName = "users"';
  users.viewRule = 'id = @request.auth.id && @request.auth.collectionName = "users"';
  users.createRule = null;
  users.updateRule = 'id = @request.auth.id && @request.auth.collectionName = "users"';
  users.deleteRule = null;
  users.mfa.enabled = true;
  users.mfa.rule = "";
  users.otp.enabled = true;
  users.passwordAuth.enabled = true;
  users.passwordAuth.identityFields = ["email"];
  app.save(users);

  // 2. workspaces
  const workspaces = new Collection({
    name: "workspaces",
    type: "base",
    fields: [
      { name: "name", type: "text", required: true },
      { name: "color", type: "text" },
      { name: "status_interval_min", type: "number", min: 1, max: 60, onlyInt: true },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_workspaces_name ON workspaces (name)",
    ],
    listRule: `${OWNER_RULE} || (${NODE_ACTIVE} && id = @request.auth.workspace)`,
    viewRule: `${OWNER_RULE} || (${NODE_ACTIVE} && id = @request.auth.workspace)`,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(workspaces);

  // 3. nodes (auth collection)
  const nodes = new Collection({
    name: "nodes",
    type: "auth",
    fields: [
      { name: "machine", type: "text", required: true },
      {
        name: "harness",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["claude-code", "codex", "antigravity", "opencode", "cowork"],
      },
      {
        name: "workspace",
        type: "relation",
        required: true,
        collectionId: workspaces.id,
        maxSelect: 1,
      },
      { name: "revoked", type: "bool" },
      { name: "last_seen", type: "date" },
    ],
    authRule: "revoked = false",
    passwordAuth: {
      enabled: true,
      identityFields: ["email"],
    },
    listRule: `${OWNER_RULE} || (${NODE_ACTIVE} && id = @request.auth.id)`,
    viewRule: `${OWNER_RULE} || (${NODE_ACTIVE} && id = @request.auth.id)`,
    createRule: null,
    updateRule: null,
    deleteRule: null,
  });
  app.save(nodes);

  // 4. projects
  const projects = new Collection({
    name: "projects",
    type: "base",
    fields: [
      {
        name: "workspace",
        type: "relation",
        required: true,
        collectionId: workspaces.id,
        maxSelect: 1,
      },
      { name: "key", type: "text", required: true },
      { name: "title", type: "text", max: 200 },
      { name: "goal", type: "text", max: 1000 },
      { name: "status", type: "text", max: 1000 },
      {
        name: "env",
        type: "select",
        maxSelect: 1,
        values: ["dev", "prod"],
      },
      { name: "archived", type: "bool" },
      { name: "status_interval_min", type: "number", min: 1, max: 60, onlyInt: true },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_projects_workspace_key ON projects (workspace, key)",
    ],
    listRule: `${OWNER_RULE} || (${NODE_ACTIVE} && workspace = @request.auth.workspace)`,
    viewRule: `${OWNER_RULE} || (${NODE_ACTIVE} && workspace = @request.auth.workspace)`,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(projects);

  // 5. sessions
  const sessions = new Collection({
    name: "sessions",
    type: "base",
    fields: [
      {
        name: "node",
        type: "relation",
        required: true,
        collectionId: nodes.id,
        maxSelect: 1,
      },
      {
        name: "project",
        type: "relation",
        required: true,
        collectionId: projects.id,
        maxSelect: 1,
      },
      { name: "harness_session_id", type: "text", required: true },
      {
        name: "state",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["working", "idle", "needs_you", "stale", "ended"],
      },
      { name: "last_event_at", type: "date" },
      { name: "status_interval_min", type: "number", min: 1, max: 60, onlyInt: true },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_sessions_node_harness_session ON sessions (node, harness_session_id)",
    ],
    listRule: `${OWNER_RULE} || (${NODE_ACTIVE} && node = @request.auth.id)`,
    viewRule: `${OWNER_RULE} || (${NODE_ACTIVE} && node = @request.auth.id)`,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(sessions);

  // 6. events
  const events = new Collection({
    name: "events",
    type: "base",
    fields: [
      {
        name: "session",
        type: "relation",
        required: true,
        collectionId: sessions.id,
        maxSelect: 1,
      },
      {
        name: "type",
        type: "select",
        required: true,
        maxSelect: 1,
        values: [
          "session.start",
          "turn.end",
          "status",
          "question",
          "permission.request",
          "error",
          "session.end",
          "heartbeat",
        ],
      },
      { name: "payload", type: "json" },
      { name: "truncated", type: "bool" },
      { name: "at", type: "date" },
    ],
    listRule: `${OWNER_RULE} || (${NODE_ACTIVE} && session.node = @request.auth.id)`,
    viewRule: `${OWNER_RULE} || (${NODE_ACTIVE} && session.node = @request.auth.id)`,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(events);

  // 7. requests
  const requests = new Collection({
    name: "requests",
    type: "base",
    fields: [
      {
        name: "session",
        type: "relation",
        required: true,
        collectionId: sessions.id,
        maxSelect: 1,
      },
      {
        name: "kind",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["question", "permission"],
      },
      { name: "summary", type: "text", max: 2000 },
      { name: "options", type: "json" },
      {
        name: "status",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["open", "closed"],
      },
    ],
    listRule: `${OWNER_RULE} || (${NODE_ACTIVE} && session.node = @request.auth.id)`,
    viewRule: `${OWNER_RULE} || (${NODE_ACTIVE} && session.node = @request.auth.id)`,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(requests);

  // 8. enrollments (superuser and hooks only)
  const enrollments = new Collection({
    name: "enrollments",
    type: "base",
    fields: [
      { name: "code_hash", type: "text", required: true },
      { name: "poll_secret_hash", type: "text", required: true },
      { name: "machine", type: "text" },
      { name: "harness", type: "text" },
      { name: "expires", type: "date" },
      { name: "failed_attempts", type: "number", onlyInt: true },
      {
        name: "status",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["pending", "approved", "collected", "locked"],
      },
      { name: "credentials", type: "json", hidden: true },
    ],
    listRule: null,
    viewRule: null,
    createRule: null,
    updateRule: null,
    deleteRule: null,
  });
  app.save(enrollments);

  // 9. setup_tokens (superuser and hooks only)
  const setupTokens = new Collection({
    name: "setup_tokens",
    type: "base",
    fields: [
      { name: "token_hash", type: "text", required: true },
      { name: "used", type: "bool" },
    ],
    listRule: null,
    viewRule: null,
    createRule: null,
    updateRule: null,
    deleteRule: null,
  });
  app.save(setupTokens);
}, (app) => {
  for (const name of [
    "setup_tokens",
    "enrollments",
    "requests",
    "events",
    "sessions",
    "projects",
    "nodes",
    "workspaces",
  ]) {
    try {
      const col = app.findCollectionByNameOrId(name);
      app.delete(col);
    } catch (_) {
      // ignore if already removed
    }
  }
});
