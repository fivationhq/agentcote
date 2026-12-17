/// <reference path="../pb_data/types.d.ts" />

// "Isolated" only keeps a project out of collaboration (chat, peers, memory,
// claims). Machines in the workspace see its project and sessions again, as
// in 1.0, so `cote context` works on another machine. Projects from before
// a02 get an explicit "isolated" instead of an empty value.
migrate((app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const NODE_ACTIVE = '@request.auth.collectionName = "nodes" && @request.auth.revoked = false';
  const projects = app.findCollectionByNameOrId("projects");
  const rule = `${OWNER_RULE} || (${NODE_ACTIVE} && workspace = @request.auth.workspace)`;
  projects.listRule = rule;
  projects.viewRule = rule;
  app.save(projects);
  app.db().newQuery("UPDATE projects SET sensitivity = 'isolated' WHERE sensitivity IS NULL OR sensitivity = ''").execute();
}, (app) => {
  const OWNER_RULE = '@request.auth.collectionName = "users"';
  const NODE_ACTIVE = '@request.auth.collectionName = "nodes" && @request.auth.revoked = false';
  const projects = app.findCollectionByNameOrId("projects");
  const rule = `${OWNER_RULE} || (${NODE_ACTIVE} && workspace = @request.auth.workspace && (sensitivity != "isolated" || sessions_via_project.node ?= @request.auth.id))`;
  projects.listRule = rule;
  projects.viewRule = rule;
  app.save(projects);
});
