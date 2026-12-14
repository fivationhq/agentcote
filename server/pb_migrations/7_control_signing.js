/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const users = app.findCollectionByNameOrId("users");

  // 1. signing_keys (owner Ed25519 control signing key + optional zero-knowledge encrypted backup)
  const signingKeys = new Collection({
    name: "signing_keys",
    type: "base",
    fields: [
      {
        name: "user",
        type: "relation",
        required: true,
        collectionId: users.id,
        maxSelect: 1,
        cascadeDelete: true,
      },
      { name: "public_key", type: "text", required: true, max: 128 },
      { name: "key_id", type: "text", required: true, max: 32 },
      { name: "encrypted_backup", type: "text", max: 4096 },
      { name: "rotated_at", type: "date" },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_signing_keys_user ON signing_keys (user)",
    ],
    listRule: null,
    viewRule: null,
    createRule: null,
    updateRule: null,
    deleteRule: null,
  });
  app.save(signingKeys);

  // 2. Extend messages with Ed25519 signature envelope fields
  const messages = app.findCollectionByNameOrId("messages");
  messages.fields.add(new TextField({ name: "sig_version", max: 16 }));
  messages.fields.add(new TextField({ name: "sig_key_id", max: 32 }));
  messages.fields.add(new TextField({ name: "sig_nonce", max: 64 }));
  messages.fields.add(new NumberField({ name: "sig_at", onlyInt: true }));
  messages.fields.add(new NumberField({ name: "sig_expires", onlyInt: true }));
  messages.fields.add(new TextField({ name: "signature", max: 128 }));
  app.save(messages);

  // 3. Extend nodes with signing_policy ("required" | "pinned" | "off")
  const nodes = app.findCollectionByNameOrId("nodes");
  nodes.fields.add(new TextField({ name: "signing_policy", max: 20 }));
  app.save(nodes);
}, (app) => {
  try {
    const col = app.findCollectionByNameOrId("signing_keys");
    app.delete(col);
  } catch (_) {
    // ignore
  }
  try {
    const messages = app.findCollectionByNameOrId("messages");
    for (const name of ["sig_version", "sig_key_id", "sig_nonce", "sig_at", "sig_expires", "signature"]) {
      messages.fields.removeByName(name);
    }
    app.save(messages);
  } catch (_) {
    // ignore
  }
  try {
    const nodes = app.findCollectionByNameOrId("nodes");
    nodes.fields.removeByName("signing_policy");
    app.save(nodes);
  } catch (_) {
    // ignore
  }
});
