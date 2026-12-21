/// <reference path="../pb_data/types.d.ts" />

// The project a message was written for. A session keeps its id when it moves to
// another project, and must not get the message there. Empty means any project.
migrate((app) => {
  const messages = app.findCollectionByNameOrId("messages");
  messages.fields.add(new RelationField({
    name: "project",
    collectionId: app.findCollectionByNameOrId("projects").id,
    maxSelect: 1,
    // Clearing it instead would let the message through anywhere.
    cascadeDelete: true,
  }));
  app.save(messages);
  app.db().newQuery("UPDATE messages SET project = COALESCE((SELECT project FROM sessions WHERE sessions.id = messages.session), '') WHERE status = 'queued'").execute();
}, (app) => {
  const messages = app.findCollectionByNameOrId("messages");
  messages.fields.removeByName("project");
  app.save(messages);
});
