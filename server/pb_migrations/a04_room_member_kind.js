/// <reference path="../pb_data/types.d.ts" />

// room_members.member_kind (project | session) makes session scoping explicit, and
// session.cascadeDelete=true removes a session-scoped member when its session is
// pruned. Before this, a pruned session left an empty session field, which matched
// every session of the project and silently widened room access.
// Backfill: rows with a session become "session", the rest "project". No rows deleted.
migrate((app) => {
  const col = app.findCollectionByNameOrId("room_members");
  if (!col.fields.getByName("member_kind")) {
    col.fields.add(
      new SelectField({
        name: "member_kind",
        maxSelect: 1,
        values: ["project", "session"],
      })
    );
  }
  col.fields.getByName("session").cascadeDelete = true;
  app.save(col);

  app.db().newQuery("UPDATE room_members SET member_kind = 'session' WHERE session != '' AND session IS NOT NULL").execute();
  app.db().newQuery("UPDATE room_members SET member_kind = 'project' WHERE session = '' OR session IS NULL").execute();

  // Required only after the backfill so existing rows stay valid.
  col.fields.getByName("member_kind").required = true;
  app.save(col);
}, (app) => {
  const col = app.findCollectionByNameOrId("room_members");
  col.fields.removeByName("member_kind");
  col.fields.getByName("session").cascadeDelete = false;
  app.save(col);
});
