/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const users = app.findCollectionByNameOrId("users");

  const totpSecrets = new Collection({
    name: "totp_secrets",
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
      { name: "secret", type: "text", required: true },
      { name: "last_used_step", type: "number", onlyInt: true },
      { name: "recovery_hashes", type: "json" },
    ],
    indexes: [
      "CREATE UNIQUE INDEX idx_totp_secrets_user ON totp_secrets (user)",
    ],
    listRule: null,
    viewRule: null,
    createRule: null,
    updateRule: null,
    deleteRule: null,
  });

  app.save(totpSecrets);
}, (app) => {
  try {
    const col = app.findCollectionByNameOrId("totp_secrets");
    app.delete(col);
  } catch (_) {
    // ignore if already removed
  }
});
