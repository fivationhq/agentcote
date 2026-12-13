/// <reference path="../pb_data/types.d.ts" />

migrate((app) => {
  const nodes = app.findCollectionByNameOrId("nodes");
  if (!nodes.fields.getByName("api_token_hash")) {
    nodes.fields.add(
      new TextField({
        name: "api_token_hash",
        max: 128,
        hidden: true,
      })
    );
  }
  const idx = "CREATE INDEX idx_nodes_api_token_hash ON nodes (api_token_hash)";
  if (!nodes.indexes.includes(idx)) {
    nodes.indexes.push(idx);
  }
  app.save(nodes);
}, (app) => {
  try {
    const nodes = app.findCollectionByNameOrId("nodes");
    nodes.fields.removeByName("api_token_hash");
    nodes.indexes = nodes.indexes.filter((s) => !String(s).includes("idx_nodes_api_token_hash"));
    app.save(nodes);
  } catch (_) {
    // ignore if already removed
  }
});
