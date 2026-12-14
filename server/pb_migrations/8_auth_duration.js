/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const users = app.findCollectionByNameOrId("users");
  // Owner login tokens remain valid for 7 days (exceeds >=5 day requirement).
  users.authToken.duration = 7 * 24 * 3600;
  app.save(users);
}, (app) => {
  try {
    const users = app.findCollectionByNameOrId("users");
    users.authToken.duration = 86400;
    app.save(users);
  } catch (_) {
    // ignore
  }
});
