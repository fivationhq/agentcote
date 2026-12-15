/// <reference path="../pb_data/types.d.ts" />

// v1.1.0-beta collaboration schema:
// - workspaces.default_sensitivity ("isolated" | "standard")
// - projects.sensitivity ("isolated" | "standard") + tightened node list/view rule
// - rooms, room_members, room_cursors, room_messages (all OWNER_RULE only so nodes
//   cannot read pending/rejected messages or DMs over REST or PocketBase SSE)
migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const NODE_ACTIVE = '@request.auth.collectionName = "nodes" && @request.auth.revoked = false';

  const workspaces = app.findCollectionByNameOrId("workspaces");
  if (!workspaces.fields.getByName("default_sensitivity")) {
    workspaces.fields.add(
      new SelectField({
        name: "default_sensitivity",
        maxSelect: 1,
        values: ["isolated", "standard"],
      })
    );
    app.save(workspaces);
  }

  const projects = app.findCollectionByNameOrId("projects");
  if (!projects.fields.getByName("sensitivity")) {
    projects.fields.add(
      new SelectField({
        name: "sensitivity",
        maxSelect: 1,
        values: ["isolated", "standard"],
      })
    );
  }
  const projectReadRule = `${OWNER_RULE} || (${NODE_ACTIVE} && workspace = @request.auth.workspace && (sensitivity != "isolated" || sessions_via_project.node ?= @request.auth.id))`;
  projects.listRule = projectReadRule;
  projects.viewRule = projectReadRule;
  app.save(projects);

  const nodes = app.findCollectionByNameOrId("nodes");
  const sessions = app.findCollectionByNameOrId("sessions");

  // 1. rooms
  const rooms = new Collection({
    name: "rooms",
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
        name: "kind",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["general", "dm", "group"],
      },
      { name: "name", type: "text", required: true, max: 80 },
      {
        name: "policy",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["moderated", "open", "paused"],
      },
      { name: "last_seq", type: "number", onlyInt: true, min: 0 },
      { name: "turn_budget", type: "number", onlyInt: true, min: 1, max: 100 },
      { name: "turns_used", type: "number", onlyInt: true, min: 0 },
      { name: "archived", type: "bool" },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_rooms_workspace_name ON rooms (workspace, name)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(rooms);

  // 2. room_members (explicit dm/group membership; #general is implicit for standard projects)
  const roomMembers = new Collection({
    name: "room_members",
    type: "base",
    fields: [
      {
        name: "room",
        type: "relation",
        required: true,
        collectionId: rooms.id,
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
        name: "harness",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["any", "claude-code", "codex", "antigravity", "opencode", "cowork"],
      },
      {
        name: "session",
        type: "relation",
        collectionId: sessions.id,
        maxSelect: 1,
        cascadeDelete: false,
      },
    ],
    indexes: [
      "CREATE INDEX idx_room_members_room_project ON room_members (room, project)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(roomMembers);

  // 3. room_cursors (per room, node, project so two machines never consume each other's unreads)
  const roomCursors = new Collection({
    name: "room_cursors",
    type: "base",
    fields: [
      {
        name: "room",
        type: "relation",
        required: true,
        collectionId: rooms.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      {
        name: "node",
        type: "relation",
        required: true,
        collectionId: nodes.id,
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
      { name: "last_read_seq", type: "number", onlyInt: true, min: 0 },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_room_cursors_unique ON room_cursors (room, node, project)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(roomCursors);

  // 4. room_messages (seq assigned strictly at publish time; UNIQUE(room, seq) for published rows)
  const roomMessages = new Collection({
    name: "room_messages",
    type: "base",
    fields: [
      {
        name: "room",
        type: "relation",
        required: true,
        collectionId: rooms.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      { name: "seq", type: "number", onlyInt: true, min: 0 },
      {
        name: "sender_type",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["owner", "agent"],
      },
      {
        name: "sender_session",
        type: "relation",
        collectionId: sessions.id,
        maxSelect: 1,
        cascadeDelete: false,
      },
      {
        name: "sender_project",
        type: "relation",
        collectionId: projects.id,
        maxSelect: 1,
        cascadeDelete: false,
      },
      { name: "sender_label", type: "text", required: true, max: 120 },
      { name: "mentions", type: "json" },
      {
        name: "kind",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["note", "ask", "answer", "handoff", "review", "action"],
      },
      { name: "body", type: "text", required: true, max: 4000 },
      {
        name: "status",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["pending", "published", "rejected"],
      },
      { name: "at", type: "date", required: true },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_room_messages_room_seq ON room_messages (room, seq) WHERE status = 'published'",
      "CREATE INDEX idx_room_messages_room_status_at ON room_messages (room, status, at)",
    ],
    listRule: OWNER_RULE,
    viewRule: OWNER_RULE,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });
  app.save(roomMessages);
}, (app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const NODE_ACTIVE = '@request.auth.collectionName = "nodes" && @request.auth.revoked = false';

  for (const name of ["room_messages", "room_cursors", "room_members", "rooms"]) {
    try {
      const col = app.findCollectionByNameOrId(name);
      app.delete(col);
    } catch (_) {
      // ignore
    }
  }
  try {
    const projects = app.findCollectionByNameOrId("projects");
    if (projects.fields.getByName("sensitivity")) {
      projects.fields.removeByName("sensitivity");
    }
    const origRule = `${OWNER_RULE} || (${NODE_ACTIVE} && workspace = @request.auth.workspace)`;
    projects.listRule = origRule;
    projects.viewRule = origRule;
    app.save(projects);
  } catch (_) {
    // ignore
  }
  try {
    const workspaces = app.findCollectionByNameOrId("workspaces");
    if (workspaces.fields.getByName("default_sensitivity")) {
      workspaces.fields.removeByName("default_sensitivity");
      app.save(workspaces);
    }
  } catch (_) {
    // ignore
  }
});
