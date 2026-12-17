/// <reference path="../pb_data/types.d.ts" />

routerAdd("POST", "/api/cote/enroll/start", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const body = e.requestInfo().body || {};

  const machine = String(body.machine || "").trim();
  const harness = String(body.harness || "").trim();
  const validHarnesses = ["claude-code", "codex", "antigravity", "opencode", "cowork"];

  if (!machine || !validHarnesses.includes(harness)) {
    return e.json(400, { error: "invalid_machine_or_harness" });
  }

  const nowStr = new DateTime().string();
  const activePending = $app.findRecordsByFilter(
    "enrollments",
    'status = "pending" && expires > {:now}',
    "",
    21,
    0,
    { now: nowStr }
  );
  if (activePending && activePending.length >= 20) {
    return e.json(429, { error: "too_many_pending_enrollments" });
  }

  const rawTTL = parseInt($os.getenv("COTE_ENROLL_TTL_SEC") || $os.getenv("HUB_ENROLL_TTL_SEC") || "600", 10);
  const ttlSec = rawTTL > 0 ? rawTTL : 600;
  const expiresISO = new Date(Date.now() + ttlSec * 1000).toISOString();

  const code = util.randomCode(8);
  const pollSecret = $security.randomString(48);

  const col = $app.findCollectionByNameOrId("enrollments");
  const rec = new Record(col);
  rec.set("code_hash", util.sha256hex(code));
  rec.set("poll_secret_hash", util.sha256hex(pollSecret));
  rec.set("machine", machine);
  rec.set("harness", harness);
  rec.set("expires", expiresISO);
  rec.set("failed_attempts", 0);
  rec.set("status", "pending");
  $app.save(rec);

  return e.json(200, {
    enroll_id: rec.id,
    code: code,
    poll_secret: pollSecret,
    expires: rec.getString("expires"),
  });
});

routerAdd("POST", "/api/cote/enroll/approve", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const normalizedCode = String(body.code || "").replace(/[\s-]+/g, "").toUpperCase();
  const rawWsIDs = Array.isArray(body.workspace_ids) ? body.workspace_ids : [];
  const rawCreateNames = Array.isArray(body.create_workspaces) ? body.create_workspaces : [];

  const wsIDs = [];
  const seen = {};
  for (let i = 0; i < rawWsIDs.length; i++) {
    const id = String(rawWsIDs[i] || "").trim();
    if (id && !seen[id]) {
      seen[id] = true;
      wsIDs.push(id);
    }
  }

  const createNames = [];
  const seenCreateLower = {};
  for (let i = 0; i < rawCreateNames.length && createNames.length < 20; i++) {
    const name = String(rawCreateNames[i] || "").trim().slice(0, 100);
    if (!name) {
      continue;
    }
    const lower = name.toLowerCase();
    if (!seenCreateLower[lower]) {
      seenCreateLower[lower] = true;
      createNames.push(name);
    }
  }

  if (!normalizedCode) {
    return e.json(400, { error: "code_required" });
  }
  if (wsIDs.length === 0 && createNames.length === 0) {
    return e.json(400, { error: "workspace_ids_required" });
  }

  const codeHash = util.sha256hex(normalizedCode);
  let status = 500;
  let resp = { error: "approve_failed" };

  $app.runInTransaction((txApp) => {
    const matches = txApp.findRecordsByFilter(
      "enrollments",
      "code_hash = {:hash}",
      "",
      1,
      0,
      { hash: codeHash }
    );

    if (!matches || matches.length === 0) {
      // Wrong code: increment failed_attempts on all non-expired pending enrollments.
      const nowStr = new DateTime().string();
      const pending = txApp.findRecordsByFilter(
        "enrollments",
        'status = "pending" && expires > {:now}',
        "",
        100,
        0,
        { now: nowStr }
      );
      for (let i = 0; i < pending.length; i++) {
        const p = pending[i];
        const nextAttempts = p.getInt("failed_attempts") + 1;
        p.set("failed_attempts", nextAttempts);
        if (nextAttempts >= 5) {
          p.set("status", "locked");
        }
        txApp.save(p);
      }
      status = 403;
      resp = { error: "invalid_code" };
      return;
    }

    const rec = matches[0];
    const recStatus = rec.getString("status");
    if (recStatus === "locked") {
      status = 423;
      resp = { error: "enrollment_locked" };
      return;
    }
    if (recStatus !== "pending") {
      status = 410;
      resp = { error: "enrollment_not_pending" };
      return;
    }

    const exp = rec.getDateTime("expires");
    if (!exp.isZero() && exp.before(new DateTime())) {
      status = 410;
      resp = { error: "enrollment_expired" };
      return;
    }

    // Validate all requested existing workspaces and atomically create any requested new ones.
    const workspaces = [];
    const seenWsIDs = {};
    for (let i = 0; i < wsIDs.length; i++) {
      let ws;
      try {
        ws = txApp.findRecordById("workspaces", wsIDs[i]);
      } catch (_) {
        status = 400;
        resp = { error: "invalid_workspace", workspace_id: wsIDs[i] };
        return;
      }
      if (!seenWsIDs[ws.id]) {
        seenWsIDs[ws.id] = true;
        workspaces.push(ws);
      }
    }

    if (createNames.length > 0) {
      const palette = ["#2563eb", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#db2777"];
      const existingAll = txApp.findRecordsByFilter("workspaces", "id != ''", "", 500, 0) || [];
      const byLower = {};
      for (let i = 0; i < existingAll.length; i++) {
        byLower[existingAll[i].getString("name").toLowerCase()] = existingAll[i];
      }
      const wsCol = txApp.findCollectionByNameOrId("workspaces");
      let colorOffset = existingAll.length;

      for (let i = 0; i < createNames.length; i++) {
        const wsName = createNames[i];
        const lower = wsName.toLowerCase();
        let ws = byLower[lower];
        if (!ws) {
          ws = new Record(wsCol);
          ws.set("name", wsName);
          ws.set("color", palette[colorOffset % palette.length]);
          ws.set("status_interval_min", 5);
          txApp.save(ws);
          byLower[lower] = ws;
          colorOffset++;
        }
        if (!seenWsIDs[ws.id]) {
          seenWsIDs[ws.id] = true;
          workspaces.push(ws);
        }
      }
    }

    if (workspaces.length === 0) {
      status = 400;
      resp = { error: "workspace_ids_required" };
      return;
    }

    const nodesCol = txApp.findCollectionByNameOrId("nodes");
    const creds = [];

    for (let i = 0; i < workspaces.length; i++) {
      const ws = workspaces[i];
      const identity = "node-" + $security.randomString(16).toLowerCase() + "@nodes.agentcote.local";
      const password = $security.randomString(40);

      const node = new Record(nodesCol);
      node.set("email", identity);
      node.set("machine", rec.getString("machine"));
      node.set("harness", rec.getString("harness"));
      node.set("workspace", ws.id);
      node.set("revoked", false);
      node.set("verified", true);
      node.setPassword(password);
      txApp.save(node);

      creds.push({
        workspace_id: ws.id,
        workspace_name: ws.getString("name"),
        node_id: node.id,
        identity: identity,
        password: password,
      });
    }

    rec.set("credentials", creds);
    rec.set("status", "approved");
    txApp.save(rec);

    status = 200;
    resp = {
      ok: true,
      enroll_id: rec.id,
      nodes_created: creds.length,
    };
  });

  if (status === 200) {
    util.writeAudit($app, "node.enroll", util.actorLabel(e), resp.enroll_id, "approved enrollment nodes=" + resp.nodes_created);
  }

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/enroll/poll", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const body = e.requestInfo().body || {};

  const enrollID = String(body.enroll_id || "").trim();
  const pollSecret = String(body.poll_secret || "");

  if (!enrollID || !pollSecret) {
    return e.json(403, { error: "invalid_poll" });
  }

  const secretHash = util.sha256hex(pollSecret);
  let status = 500;
  let resp = { error: "poll_failed" };

  $app.runInTransaction((txApp) => {
    let rec;
    try {
      rec = txApp.findRecordById("enrollments", enrollID);
    } catch (_) {
      status = 403;
      resp = { error: "invalid_poll" };
      return;
    }

    if (!$security.equal(secretHash, rec.getString("poll_secret_hash"))) {
      status = 403;
      resp = { error: "invalid_poll" };
      return;
    }

    const recStatus = rec.getString("status");
    if (recStatus === "collected" || recStatus === "locked") {
      status = 410;
      resp = { error: "enrollment_unavailable" };
      return;
    }

    const exp = rec.getDateTime("expires");
    if (!exp.isZero() && exp.before(new DateTime())) {
      rec.set("credentials", null);
      txApp.save(rec);
      status = 410;
      resp = { error: "enrollment_expired" };
      return;
    }

    if (recStatus === "pending") {
      status = 200;
      resp = { status: "pending" };
      return;
    }

    if (recStatus === "approved") {
      let creds = [];
      const raw = rec.getString("credentials");
      if (raw) {
        creds = JSON.parse(raw);
      }
      rec.set("credentials", null);
      rec.set("status", "collected");
      txApp.save(rec);

      status = 200;
      resp = {
        status: "approved",
        credentials: creds,
      };
      return;
    }

    status = 410;
    resp = { error: "enrollment_unavailable" };
  });

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/node/revoke", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const nodeID = String(body.node_id || "").trim();
  if (!nodeID) {
    return e.json(400, { error: "node_id_required" });
  }

  let status = 500;
  let resp = { error: "revoke_failed" };

  $app.runInTransaction((txApp) => {
    let node;
    try {
      node = txApp.findRecordById("nodes", nodeID);
    } catch (_) {
      status = 404;
      resp = { error: "not_found" };
      return;
    }

    node.set("revoked", true);
    node.set("api_token_hash", "");
    node.setPassword($security.randomString(40));
    node.refreshTokenKey();
    txApp.save(node);

    status = 200;
    resp = { ok: true, node_id: nodeID };
  });

  if (status === 200) {
    util.writeAudit($app, "node.revoke", util.actorLabel(e), nodeID, "revoked node");
  }

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/node/token", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const machine = String(body.machine || "").trim();
  const harness = String(body.harness || "").trim();
  const workspaceID = String(body.workspace_id || "").trim();

  const allowedHarnesses = ["claude-code", "codex", "antigravity", "opencode", "cowork"];
  if (!machine || machine.length > 100 || !allowedHarnesses.includes(harness)) {
    return e.json(400, { error: "invalid_machine_or_harness" });
  }
  if (!workspaceID) {
    return e.json(400, { error: "workspace_id_required" });
  }

  let status = 500;
  let resp = { error: "node_token_create_failed" };

  $app.runInTransaction((txApp) => {
    let ws;
    try {
      ws = txApp.findRecordById("workspaces", workspaceID);
    } catch (_) {
      status = 400;
      resp = { error: "invalid_workspace" };
      return;
    }

    const rawToken = "cote_nt_" + $security.randomString(32);
    const tokenHash = util.sha256hex(rawToken);
    const nodesCol = txApp.findCollectionByNameOrId("nodes");
    const node = new Record(nodesCol);
    const email = "node-" + $security.randomString(16).toLowerCase() + "@nodes.local";
    const pw = $security.randomString(40);
    node.set("email", email);
    node.setPassword(pw);
    node.set("verified", true);
    node.set("machine", machine);
    node.set("harness", harness);
    node.set("workspace", ws.id);
    node.set("revoked", false);
    node.set("api_token_hash", tokenHash);
    txApp.save(node);

    status = 200;
    resp = {
      node_id: node.id,
      workspace_id: ws.id,
      workspace_name: ws.getString("name"),
      machine: machine,
      harness: harness,
      token: rawToken,
    };
  });

  if (status === 200) {
    util.writeAudit($app, "node.enroll", util.actorLabel(e), resp.node_id, "created token node machine=" + machine + " harness=" + harness);
  }

  e.response.header().set("Cache-Control", "no-store");
  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/node/update", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const nodeID = String(body.node_id || "").trim();
  if (!nodeID) {
    return e.json(400, { error: "node_id_required" });
  }
  const label = String(body.label === undefined || body.label === null ? "" : body.label).trim().slice(0, 100);

  let status = 500;
  let resp = { error: "node_update_failed" };

  $app.runInTransaction((txApp) => {
    let node;
    try {
      node = txApp.findRecordById("nodes", nodeID);
    } catch (_) {
      status = 404;
      resp = { error: "not_found" };
      return;
    }

    node.set("label", label);
    txApp.save(node);

    status = 200;
    resp = { ok: true, node_id: node.id, label: label };
  });

  if (status === 200) {
    util.writeAudit($app, "node.rename", util.actorLabel(e), nodeID, "label=" + label);
  }

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/nodes/prune-revoked", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  let pruned = 0;

  $app.runInTransaction((txApp) => {
    const revokedNodes = txApp.findRecordsByFilter("nodes", "revoked = true", "", 500, 0) || [];
    for (let i = 0; i < revokedNodes.length; i++) {
      const n = revokedNodes[i];
      const activeSessions = txApp.findRecordsByFilter(
        "sessions",
        'node = {:nid} && state != "ended"',
        "",
        1,
        0,
        { nid: n.id }
      ) || [];
      if (activeSessions.length > 0) {
        continue;
      }

      // Clean up ended sessions and their child records before deleting the node.
      while (true) {
        const endedSessions = txApp.findRecordsByFilter(
          "sessions",
          "node = {:nid}",
          "",
          200,
          0,
          { nid: n.id }
        ) || [];
        if (endedSessions.length === 0) break;
        for (let sIdx = 0; sIdx < endedSessions.length; sIdx++) {
          const s = endedSessions[sIdx];
          const deleteBatch = (colName) => {
            while (true) {
              const recs = txApp.findRecordsByFilter(
                colName,
                "session = {:sid}",
                "",
                200,
                0,
                { sid: s.id }
              ) || [];
              if (recs.length === 0) break;
              for (let j = 0; j < recs.length; j++) {
                txApp.delete(recs[j]);
              }
            }
          };
          deleteBatch("messages");
          deleteBatch("requests");
          deleteBatch("events");
          txApp.delete(s);
        }
      }

      txApp.delete(n);
      pruned++;
    }
  });

  if (pruned > 0) {
    util.writeAudit($app, "node.prune_revoked", util.actorLabel(e), "nodes", "pruned=" + pruned);
  }

  return e.json(200, { ok: true, pruned: pruned });
});

routerAdd("GET", "/api/cote/me", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const node = util.nodeOrDeny(e);

  const telemetry = util.extractNodeTelemetry(e, null);
  if (telemetry.modeCap || telemetry.cliVersion || telemetry.signingPolicy || telemetry.installation) {
    try {
      // One transaction: read, check and save together, so a stale read cannot overwrite a pin or a revocation.
      $app.runInTransaction((txApp) => {
        const freshNode = txApp.findRecordById("nodes", node.id);
        if (freshNode.getBool("revoked")) return;
        if (util.applyNodeTelemetry(freshNode, telemetry)) txApp.save(freshNode);
      });
    } catch (_) {
      // ignore telemetry persistence errors
    }
  }

  let wsName = "";
  let intervalMin = 5;
  try {
    const ws = $app.findRecordById("workspaces", node.getString("workspace"));
    if (ws) {
      wsName = ws.getString("name");
      const iv = ws.getInt("status_interval_min");
      if (iv >= 5 && iv <= 60) {
        intervalMin = iv;
      }
    }
  } catch (_) {
    // fallback to default 5 min
  }

  let signingKeyInfo = { enabled: false };
  try {
    const skRecs = $app.findRecordsByFilter("signing_keys", "id != ''", "-rotated_at", 1, 0) || [];
    if (skRecs.length > 0) {
      signingKeyInfo = {
        enabled: true,
        key_id: skRecs[0].getString("key_id"),
        public_key: skRecs[0].getString("public_key"),
      };
    }
  } catch (_) {
    // ignore
  }

  return e.json(200, {
    node_id: node.id,
    workspace: node.getString("workspace"),
    workspace_name: wsName,
    status_interval_min: intervalMin,
    signing_key: signingKeyInfo,
  });
});
