/// <reference path="../pb_data/types.d.ts" />

// Add per-session last_status so multiple harnesses on the same project
// (e.g. Claude Code and Antigravity) display their own status instead of
// overwriting each other via the shared projects.status field.
migrate((app) => {
  const sessions = app.findCollectionByNameOrId("sessions");
  if (!sessions.fields.getByName("last_status")) {
    sessions.fields.add(new TextField({ name: "last_status", max: 1000 }));
    app.save(sessions);
  }
}, (app) => {
  try {
    const sessions = app.findCollectionByNameOrId("sessions");
    if (sessions.fields.getByName("last_status")) {
      sessions.fields.removeByName("last_status");
      app.save(sessions);
    }
  } catch (_) {
    // ignore if already removed
  }
});
