/// <reference path="../pb_data/types.d.ts" />

// Shared Workspace Memory and Advisory Claims routes (since 1.1).

// ---------------------------------------------------------------------------
// Workspace Memory (node routes)
// ---------------------------------------------------------------------------

routerAdd("GET", "/api/cote/memory", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const q = e.request.url.query();
  const projectKey = String(q.get("project_key") || "").trim();
  const sessionID = String(q.get("session_id") || "").trim();
  const filterKey = String(q.get("key") || "").trim();

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    const resolved = h.resolveLiveStandardSession(txApp, node, sessionID, projectKey);
    if (resolved.status !== 200) {
      status = resolved.status;
      resp = { error: resolved.error };
      return;
    }

    const wsID = node.getString("workspace");
    const filter = filterKey
      ? 'workspace = {:ws} && status = "published" && key = {:key}'
      : 'workspace = {:ws} && status = "published"';
    const params = filterKey ? { ws: wsID, key: filterKey } : { ws: wsID };
    const recs = txApp.findRecordsByFilter("workspace_memory", filter, "key", 200, 0, params) || [];

    const entries = [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      const bodyStr = r.getString("body");
      const ownerVerified =
        r.getBool("verified") &&
        r.getString("verified_body_hash") !== "" &&
        h.util.sha256hex(bodyStr) === r.getString("verified_body_hash");
      entries.push({
        id: r.id,
        key: r.getString("key"),
        category: r.getString("category"),
        body: bodyStr,
        owner_verified: ownerVerified,
        status: r.getString("status"),
        updated_at: r.getString("updated_at"),
      });
    }
    resp = { entries: entries };
  });

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/memory/propose", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const projectKey = String(body.project_key || "").trim();
  const sessionID = String(body.session_id || "").trim();
  const key = String(body.key || "").trim().toLowerCase();
  const category = String(body.category || "gotcha").trim();
  const rawText = String(body.body || "").trim();

  if (!/^[a-z0-9][a-z0-9._-]{0,79}$/.test(key)) {
    return e.json(400, { error: "invalid_key" });
  }
  if (!["decision", "contract", "gotcha", "rule"].includes(category)) {
    return e.json(400, { error: "invalid_category" });
  }
  if (!rawText) {
    return e.json(400, { error: "body_required" });
  }
  if (h.util.hasSecretPattern(rawText)) {
    return e.json(400, { error: "secret_rejected" });
  }
  const clippedBody = h.util.sliceUTF8(rawText, 2000);

  let status = 200;
  let resp = {};
  let entryID = "";

  $app.runInTransaction((txApp) => {
    const resolved = h.resolveLiveStandardSession(txApp, node, sessionID, projectKey);
    if (resolved.status !== 200) {
      status = resolved.status;
      resp = { error: resolved.error };
      return;
    }

    const wsID = node.getString("workspace");
    const existing = txApp.findRecordsByFilter(
      "workspace_memory",
      "workspace = {:ws} && key = {:key}",
      "",
      1,
      0,
      { ws: wsID, key: key }
    );

    const now = new DateTime();
    let rec;
    if (existing && existing.length > 0) {
      rec = existing[0];
      if (rec.getBool("verified")) {
        status = 409;
        resp = { error: "verified_entry_locked" };
        return;
      }
    } else {
      const col = txApp.findCollectionByNameOrId("workspace_memory");
      rec = new Record(col);
      rec.set("workspace", wsID);
      rec.set("key", key);
    }

    rec.set("category", category);
    rec.set("body", clippedBody);
    rec.set("source_project", resolved.proj.id);
    rec.set("verified", false);
    rec.set("verified_body_hash", "");
    rec.set("status", "proposed");
    rec.set("updated_at", now);
    txApp.save(rec);

    entryID = rec.id;
    resp = {
      ok: true,
      entry: {
        id: rec.id,
        key: rec.getString("key"),
        category: rec.getString("category"),
        body: rec.getString("body"),
        owner_verified: false,
        status: rec.getString("status"),
        updated_at: rec.getString("updated_at"),
      },
    };
  });

  if (status === 200 && entryID) {
    h.util.writeAudit($app, "memory.propose", h.util.actorLabel(e), entryID, `key=${key} category=${category}`);
  }
  return e.json(status, resp);
});

// ---------------------------------------------------------------------------
// Workspace Memory (owner routes)
// ---------------------------------------------------------------------------

routerAdd("GET", "/api/cote/memory/all", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const filterWs = String(e.request.url.query().get("workspace") || "").trim();
  const wsList = $app.findRecordsByFilter("workspaces", "id != ''", "name", 200, 0) || [];
  const wsByID = {};
  for (let i = 0; i < wsList.length; i++) {
    wsByID[wsList[i].id] = wsList[i].getString("name");
  }

  const filter = filterWs ? 'workspace = {:ws} && status != "archived"' : 'status != "archived"';
  const recs = $app.findRecordsByFilter(
    "workspace_memory",
    filter,
    "-updated_at",
    300,
    0,
    filterWs ? { ws: filterWs } : {}
  ) || [];

  const entries = [];
  for (let i = 0; i < recs.length; i++) {
    const r = recs[i];
    const bodyStr = r.getString("body");
    const ownerVerified =
      r.getBool("verified") &&
      r.getString("verified_body_hash") !== "" &&
      h.util.sha256hex(bodyStr) === r.getString("verified_body_hash");
    entries.push({
      id: r.id,
      workspace_id: r.getString("workspace"),
      workspace_name: wsByID[r.getString("workspace")] || "",
      key: r.getString("key"),
      category: r.getString("category"),
      body: bodyStr,
      source_project: r.getString("source_project"),
      owner_verified: ownerVerified,
      status: r.getString("status"),
      updated_at: r.getString("updated_at"),
    });
  }

  return e.json(200, { entries: entries });
});

routerAdd("POST", "/api/cote/memory/save", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const wsID = String(body.workspace_id || "").trim();
  const key = String(body.key || "").trim().toLowerCase();
  const category = String(body.category || "decision").trim();
  const rawText = String(body.body || "").trim();
  const wantVerify = body.verify === true;
  const reqStatus = String(body.status || "published").trim();

  if (!wsID || !/^[a-z0-9][a-z0-9._-]{0,79}$/.test(key) || !rawText) {
    return e.json(400, { error: "invalid_memory_fields" });
  }
  if (!["decision", "contract", "gotcha", "rule"].includes(category)) {
    return e.json(400, { error: "invalid_category" });
  }
  if (!["proposed", "published", "archived"].includes(reqStatus)) {
    return e.json(400, { error: "invalid_status" });
  }
  const clippedBody = h.util.sliceUTF8(rawText, 2000);

  let status = 200;
  let resp = {};
  let entryID = "";

  $app.runInTransaction((txApp) => {
    try {
      txApp.findRecordById("workspaces", wsID);
    } catch (_) {
      status = 404;
      resp = { error: "workspace_not_found" };
      return;
    }

    const existing = txApp.findRecordsByFilter(
      "workspace_memory",
      "workspace = {:ws} && key = {:key}",
      "",
      1,
      0,
      { ws: wsID, key: key }
    );
    let rec;
    if (existing && existing.length > 0) {
      rec = existing[0];
    } else {
      const col = txApp.findCollectionByNameOrId("workspace_memory");
      rec = new Record(col);
      rec.set("workspace", wsID);
      rec.set("key", key);
    }

    rec.set("category", category);
    rec.set("body", clippedBody);
    // Any body edit clears verification unless owner explicitly passes verify: true.
    if (wantVerify) {
      rec.set("verified", true);
      rec.set("verified_body_hash", h.util.sha256hex(clippedBody));
      rec.set("status", "published");
    } else {
      rec.set("verified", false);
      rec.set("verified_body_hash", "");
      rec.set("status", reqStatus);
    }
    rec.set("updated_at", new DateTime());
    txApp.save(rec);

    entryID = rec.id;
    resp = {
      ok: true,
      entry: {
        id: rec.id,
        workspace_id: wsID,
        key: rec.getString("key"),
        category: rec.getString("category"),
        body: rec.getString("body"),
        owner_verified: wantVerify,
        status: rec.getString("status"),
        updated_at: rec.getString("updated_at"),
      },
    };
  });

  if (status === 200 && entryID) {
    h.util.writeAudit($app, "memory.save", h.util.actorLabel(e), entryID, `key=${key} verified=${wantVerify}`);
  }
  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/memory/verify", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const id = String(body.id || "").trim();
  const decision = String(body.decision || "").trim();
  if (!id || !["verify", "publish", "unverify", "archive"].includes(decision)) {
    return e.json(400, { error: "invalid_verify_request" });
  }

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    let rec;
    try {
      rec = txApp.findRecordById("workspace_memory", id);
    } catch (_) {
      status = 404;
      resp = { error: "memory_not_found" };
      return;
    }

    const bodyStr = rec.getString("body");
    if (decision === "verify") {
      // Verify only the exact text the owner reviewed: a node may have re-proposed the key since.
      if (
        typeof body.expected_body !== "string" ||
        body.expected_body !== bodyStr ||
        String(body.expected_category || "") !== rec.getString("category")
      ) {
        status = 409;
        resp = { error: "memory_changed" };
        return;
      }
      rec.set("status", "published");
      rec.set("verified", true);
      rec.set("verified_body_hash", h.util.sha256hex(bodyStr));
    } else if (decision === "publish") {
      rec.set("status", "published");
    } else if (decision === "unverify") {
      rec.set("verified", false);
      rec.set("verified_body_hash", "");
    } else if (decision === "archive") {
      rec.set("status", "archived");
      rec.set("verified", false);
      rec.set("verified_body_hash", "");
    }
    rec.set("updated_at", new DateTime());
    txApp.save(rec);

    const ownerVerified =
      rec.getBool("verified") &&
      rec.getString("verified_body_hash") !== "" &&
      h.util.sha256hex(bodyStr) === rec.getString("verified_body_hash");
    resp = {
      ok: true,
      entry: {
        id: rec.id,
        key: rec.getString("key"),
        status: rec.getString("status"),
        owner_verified: ownerVerified,
      },
    };
  });

  if (status === 200) {
    h.util.writeAudit($app, "memory.verify", h.util.actorLabel(e), id, `decision=${decision}`);
  }
  return e.json(status, resp);
});

// ---------------------------------------------------------------------------
// Advisory Claims (node & owner routes)
// ---------------------------------------------------------------------------

routerAdd("GET", "/api/cote/claims", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const q = e.request.url.query();
  const projectKey = String(q.get("project_key") || "").trim();
  const sessionID = String(q.get("session_id") || "").trim();

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    const resolved = h.resolveLiveStandardSession(txApp, node, sessionID, projectKey);
    if (resolved.status !== 200) {
      status = resolved.status;
      resp = { error: resolved.error };
      return;
    }

    const wsID = node.getString("workspace");
    const nowStr = new DateTime().string();
    const recs = txApp.findRecordsByFilter(
      "claims",
      "workspace = {:ws} && expires_at > {:now}",
      "expires_at",
      200,
      0,
      { ws: wsID, now: nowStr }
    ) || [];

    const stdProjects = txApp.findRecordsByFilter(
      "projects",
      'workspace = {:ws} && sensitivity = "standard"',
      "",
      500,
      0,
      { ws: wsID }
    ) || [];
    const projByID = {};
    for (let i = 0; i < stdProjects.length; i++) {
      projByID[stdProjects[i].id] = stdProjects[i];
    }

    const out = [];
    for (let i = 0; i < recs.length; i++) {
      const c = recs[i];
      const p = projByID[c.getString("project")];
      if (!p) continue;
      out.push({
        id: c.id,
        project_id: p.id,
        project_key: p.getString("key"),
        project_title: p.getString("title"),
        session_id: c.getString("session"),
        resource: c.getString("resource"),
        note: c.getString("note"),
        holder_label: c.getString("holder_label"),
        expires_at: c.getString("expires_at"),
        is_mine: c.getString("session") === resolved.sess.id,
      });
    }
    resp = { claims: out };
  });

  return e.json(status, resp);
});

routerAdd("GET", "/api/cote/claims/all", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const filterWs = String(e.request.url.query().get("workspace") || "").trim();
  const nowStr = new DateTime().string();
  const filter = filterWs
    ? "workspace = {:ws} && expires_at > {:now}"
    : "expires_at > {:now}";
  const params = filterWs ? { ws: filterWs, now: nowStr } : { now: nowStr };

  const wsList = $app.findRecordsByFilter("workspaces", "id != ''", "", 200, 0) || [];
  const wsByID = {};
  for (let i = 0; i < wsList.length; i++) wsByID[wsList[i].id] = wsList[i].getString("name");

  const projList = $app.findRecordsByFilter("projects", "id != ''", "", 500, 0) || [];
  const projByID = {};
  for (let i = 0; i < projList.length; i++) projByID[projList[i].id] = projList[i];

  const recs = $app.findRecordsByFilter("claims", filter, "expires_at", 300, 0, params) || [];
  const out = [];
  for (let i = 0; i < recs.length; i++) {
    const c = recs[i];
    const p = projByID[c.getString("project")];
    out.push({
      id: c.id,
      workspace_id: c.getString("workspace"),
      workspace_name: wsByID[c.getString("workspace")] || "",
      project_id: c.getString("project"),
      project_title: p ? p.getString("title") : "",
      session_id: c.getString("session"),
      resource: c.getString("resource"),
      note: c.getString("note"),
      holder_label: c.getString("holder_label"),
      expires_at: c.getString("expires_at"),
    });
  }
  return e.json(200, { claims: out });
});

routerAdd("POST", "/api/cote/claim", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const projectKey = String(body.project_key || "").trim();
  const sessionID = String(body.session_id || "").trim();
  const resource = h.util.sliceUTF8(String(body.resource || "").trim(), 200);
  const note = h.util.sliceUTF8(String(body.note || "").trim(), 300);
  let ttlMin = parseInt(String(body.ttl_min || "30"), 10);
  if (isNaN(ttlMin) || ttlMin < 1) ttlMin = 30;
  if (ttlMin > 240) ttlMin = 240;

  if (!resource) {
    return e.json(400, { error: "resource_required" });
  }

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    const resolved = h.resolveLiveStandardSession(txApp, node, sessionID, projectKey);
    if (resolved.status !== 200) {
      status = resolved.status;
      resp = { error: resolved.error };
      return;
    }

    const nowMs = Date.now();
    const nowStr = new DateTime(new Date(nowMs).toISOString()).string();
    const expStr = new DateTime(new Date(nowMs + ttlMin * 60 * 1000).toISOString()).string();

    const existing = txApp.findRecordsByFilter(
      "claims",
      "project = {:proj} && resource = {:res}",
      "",
      1,
      0,
      { proj: resolved.proj.id, res: resource }
    );

    let rec = null;
    if (existing && existing.length > 0) {
      const cur = existing[0];
      const curExp = cur.getString("expires_at");
      // Treat expired claim as free immediately on read.
      if (curExp && curExp <= nowStr) {
        txApp.delete(cur);
      } else if (cur.getString("session") !== resolved.sess.id) {
        status = 409;
        resp = {
          error: "claim_held",
          holder_label: cur.getString("holder_label"),
          note: cur.getString("note"),
          expires_at: curExp,
        };
        return;
      } else {
        rec = cur;
      }
    }

    if (!rec) {
      const col = txApp.findCollectionByNameOrId("claims");
      rec = new Record(col);
      rec.set("workspace", node.getString("workspace"));
      rec.set("project", resolved.proj.id);
      rec.set("session", resolved.sess.id);
      rec.set("resource", resource);
    }
    rec.set("note", note);
    rec.set("holder_label", h.computeSenderLabel(node, resolved.proj));
    rec.set("expires_at", expStr);
    txApp.save(rec);

    resp = {
      ok: true,
      claim: {
        id: rec.id,
        resource: rec.getString("resource"),
        note: rec.getString("note"),
        holder_label: rec.getString("holder_label"),
        expires_at: rec.getString("expires_at"),
      },
    };
  });

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/claim/release", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const projectKey = String(body.project_key || "").trim();
  const sessionID = String(body.session_id || "").trim();
  const resource = String(body.resource || "").trim();
  if (!resource) {
    return e.json(400, { error: "resource_required" });
  }

  let status = 200;
  let resp = { ok: true, released: 0 };

  $app.runInTransaction((txApp) => {
    const resolved = h.resolveLiveStandardSession(txApp, node, sessionID, projectKey);
    if (resolved.status !== 200) {
      status = resolved.status;
      resp = { error: resolved.error };
      return;
    }

    const matches = txApp.findRecordsByFilter(
      "claims",
      "project = {:proj} && resource = {:res} && session = {:sess}",
      "",
      10,
      0,
      { proj: resolved.proj.id, res: resource, sess: resolved.sess.id }
    ) || [];
    for (let i = 0; i < matches.length; i++) {
      txApp.delete(matches[i]);
    }
    resp = { ok: true, released: matches.length };
  });

  return e.json(status, resp);
});
