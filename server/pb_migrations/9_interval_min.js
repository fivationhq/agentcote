/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  for (const name of ["workspaces", "projects", "sessions"]) {
    const col = app.findCollectionByNameOrId(name);
    const field = col.fields.getByName("status_interval_min");
    if (field) {
      field.min = 1;
      app.save(col);
    }
  }
}, (app) => {
  for (const name of ["workspaces", "projects", "sessions"]) {
    try {
      const col = app.findCollectionByNameOrId(name);
      const field = col.fields.getByName("status_interval_min");
      if (field) {
        field.min = 5;
        app.save(col);
      }
    } catch (_) {
      // ignore
    }
  }
});
