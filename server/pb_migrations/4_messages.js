/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const NODE_ACTIVE = '@request.auth.collectionName = "nodes" && @request.auth.revoked = false';

  const sessions = app.findCollectionByNameOrId("sessions");
  const requests = app.findCollectionByNameOrId("requests");

  const messages = new Collection({
    name: "messages",
    type: "base",
    fields: [
      {
        name: "session",
        type: "relation",
        required: true,
        collectionId: sessions.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      {
        name: "request",
        type: "relation",
        collectionId: requests.id,
        maxSelect: 1,
      },
      {
        name: "kind",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["instruct", "answer", "stop"],
      },
      { name: "body", type: "text", max: 4000 },
      { name: "choice", type: "text", max: 500 },
      { name: "seq", type: "number", onlyInt: true },
      {
        name: "status",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["queued", "leased", "acked", "expired", "ambiguous", "cancelled"],
      },
      { name: "lease_gen", type: "text", max: 64 },
      { name: "lease_until", type: "date" },
      {
        name: "origin",
        type: "select",
        required: true,
        maxSelect: 1,
        values: ["web", "cli", "slack"],
      },
      { name: "expires", type: "date" },
    ],
    indexes: [
      "CREATE INDEX idx_messages_session_status_seq ON messages (session, status, seq)",
    ],
    listRule: `${OWNER_RULE} || (${NODE_ACTIVE} && session.node = @request.auth.id)`,
    viewRule: `${OWNER_RULE} || (${NODE_ACTIVE} && session.node = @request.auth.id)`,
    createRule: OWNER_RULE,
    updateRule: OWNER_RULE,
    deleteRule: OWNER_RULE,
  });

  app.save(messages);
}, (app) => {
  try {
    const col = app.findCollectionByNameOrId("messages");
    app.delete(col);
  } catch (_) {
    // ignore if already removed
  }
});
