/// <reference path="../pb_data/types.d.ts" />

routerAdd("POST", "/api/cote/project", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const node = util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const key = String(body.key || "").trim();
  if (!key) {
    return e.json(400, { error: "key_required" });
  }

  const clipStr = (s, max) => String(s === undefined || s === null ? "" : s).slice(0, max);
  const lastSegment = (k) => {
    const cleaned = String(k).replace(/^path:/, "").replace(/\/+$/, "");
    const parts = cleaned.split("/").filter(Boolean);
    return parts.length > 0 ? parts[parts.length - 1] : cleaned;
  };

  let projectID = "";

  $app.runInTransaction((txApp) => {
    const now = new DateTime();
    const wsID = node.getString("workspace");

    const existing = txApp.findRecordsByFilter(
      "projects",
      "workspace = {:ws} && key = {:key}",
      "",
      1,
      0,
      { ws: wsID, key: key }
    );

    if (existing && existing.length > 0) {
      const proj = existing[0];
      let dirty = false;
      if (proj.getBool("archived")) {
        proj.set("archived", false);
        dirty = true;
      }
      if (body.status !== undefined) {
        proj.set("status", clipStr(body.status, 1000));
        dirty = true;
      }
      if (dirty) {
        txApp.save(proj);
      }
      projectID = proj.id;
    const piv = proj.getInt("status_interval_min");
    if (piv >= 5 && piv <= 60) {
      effectiveIntervalMin = piv;
    }
    } else {
      const projCol = txApp.findCollectionByNameOrId("projects");
      const proj = new Record(projCol);
      const rawTitle = body.title !== undefined && String(body.title).trim() !== ""
        ? String(body.title).trim()
        : lastSegment(key);
      proj.set("workspace", wsID);
      proj.set("key", key);
      proj.set("title", clipStr(rawTitle, 200));
      proj.set("goal", clipStr(body.goal, 1000));
      proj.set("status", clipStr(body.status, 1000));
      proj.set("env", "dev");
      proj.set("archived", false);
      txApp.save(proj);
      projectID = proj.id;
    const piv = proj.getInt("status_interval_min");
    if (piv >= 5 && piv <= 60) {
      effectiveIntervalMin = piv;
    }
    }

    const freshNode = txApp.findRecordById("nodes", node.id);
    freshNode.set("last_seen", now);
    txApp.save(freshNode);
  });

  return e.json(200, { project_id: projectID });
});

routerAdd("POST", "/api/cote/event", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const node = util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const harnessSessionID = String(body.harness_session_id || "").trim();
  const projectKey = String(body.project_key || "").trim();
  const evType = String(body.type || "").trim();

  const allowedTypes = [
    "session.start",
    "turn.end",
    "status",
    "question",
    "permission.request",
    "error",
    "session.end",
    "heartbeat",
  ];
  if (!harnessSessionID || !projectKey || !allowedTypes.includes(evType)) {
    return e.json(400, { error: "invalid_event_fields" });
  }

  const clipStr = (s, max) => String(s === undefined || s === null ? "" : s).slice(0, max);
  const lastSegment = (k) => {
    const cleaned = String(k).replace(/^path:/, "").replace(/\/+$/, "");
    const parts = cleaned.split("/").filter(Boolean);
    return parts.length > 0 ? parts[parts.length - 1] : cleaned;
  };

  const payloadObj = body.payload && typeof body.payload === "object" ? body.payload : {};
  const trunc = util.truncateJSON(payloadObj, 4096);

  let eventID = "";
  let sessionID = "";
  let projectID = "";
  let ignoredArchived = false;
  let effectiveIntervalMin = 5;

  $app.runInTransaction((txApp) => {
    const now = new DateTime();
    const wsID = node.getString("workspace");
    try {
      const wsRec = txApp.findRecordById("workspaces", wsID);
      if (wsRec) {
        const wiv = wsRec.getInt("status_interval_min");
        if (wiv >= 5 && wiv <= 60) {
          effectiveIntervalMin = wiv;
        }
      }
    } catch (_) {
      // default 5
    }

    // 1. Find or create project in node's workspace
    let proj;
    const projMatches = txApp.findRecordsByFilter(
      "projects",
      "workspace = {:ws} && key = {:key}",
      "",
      1,
      0,
      { ws: wsID, key: projectKey }
    );
    if (projMatches && projMatches.length > 0) {
      proj = projMatches[0];
      if (proj.getBool("archived")) {
        projectID = proj.id;
    const piv = proj.getInt("status_interval_min");
    if (piv >= 5 && piv <= 60) {
      effectiveIntervalMin = piv;
    }
        ignoredArchived = true;
        const freshNode = txApp.findRecordById("nodes", node.id);
        freshNode.set("last_seen", now);
        txApp.save(freshNode);
        return;
      }
    } else {
      const projCol = txApp.findCollectionByNameOrId("projects");
      proj = new Record(projCol);
      proj.set("workspace", wsID);
      proj.set("key", projectKey);
      proj.set("title", clipStr(lastSegment(projectKey), 200));
      proj.set("env", "dev");
      proj.set("archived", false);
      txApp.save(proj);
    }
    projectID = proj.id;
    const piv = proj.getInt("status_interval_min");
    if (piv >= 5 && piv <= 60) {
      effectiveIntervalMin = piv;
    }

    // 2. Find or create session for (node, harness_session_id)
    let sess;
    const sessMatches = txApp.findRecordsByFilter(
      "sessions",
      "node = {:node} && harness_session_id = {:sid}",
      "",
      1,
      0,
      { node: node.id, sid: harnessSessionID }
    );
    if (sessMatches && sessMatches.length > 0) {
      sess = sessMatches[0];
    } else {
      const sessCol = txApp.findCollectionByNameOrId("sessions");
      sess = new Record(sessCol);
      sess.set("node", node.id);
      sess.set("project", proj.id);
      sess.set("harness_session_id", harnessSessionID);
      sess.set("state", "working");
      sess.set("last_event_at", now);
      txApp.save(sess);
    }

    // End any superseded "manual" placeholder session on the same (node, project)
    if (harnessSessionID !== "manual") {
      const manualMatches = txApp.findRecordsByFilter(
        "sessions",
        'node = {:node} && project = {:proj} && harness_session_id = "manual" && state != "ended"',
        "",
        10,
        0,
        { node: node.id, proj: proj.id }
      );
      for (let i = 0; i < (manualMatches || []).length; i++) {
        manualMatches[i].set("state", "ended");
        txApp.save(manualMatches[i]);
      }
    }

    // 3. Apply state machine
    let nextState = sess.getString("state") || "working";
    if (evType === "session.start" || evType === "status") {
      nextState = "working";
    } else if (evType === "turn.end") {
      nextState = "idle";
    } else if (evType === "question" || evType === "permission.request") {
      nextState = "needs_you";
    } else if (evType === "session.end") {
      nextState = "ended";
    }

    sess.set("project", proj.id);
    sess.set("state", nextState);
    sess.set("last_event_at", now);
    txApp.save(sess);
    sessionID = sess.id;

    // 4. Insert event with server time and truncated payload
    const evCol = txApp.findCollectionByNameOrId("events");
    const evRec = new Record(evCol);
    evRec.set("session", sess.id);
    evRec.set("type", evType);
    evRec.set("payload", trunc.value);
    evRec.set("truncated", trunc.truncated);
    evRec.set("at", now);
    txApp.save(evRec);
    eventID = evRec.id;

    // 5. Update node.last_seen
    const freshNode = txApp.findRecordById("nodes", node.id);
    freshNode.set("last_seen", now);
    txApp.save(freshNode);

    // 6. Side effects: status -> projects.status, question/permission -> open request, working/idle/ended -> close open requests
    if (evType === "status" && typeof payloadObj.text === "string") {
      proj.set("status", clipStr(payloadObj.text, 1000));
      txApp.save(proj);
    }

    if (evType === "question" || evType === "permission.request") {
      const reqCol = txApp.findCollectionByNameOrId("requests");
      const reqRec = new Record(reqCol);
      reqRec.set("session", sess.id);
      reqRec.set("kind", evType === "question" ? "question" : "permission");
      reqRec.set("summary", clipStr(payloadObj.text || payloadObj.summary || "", 2000));
      if (payloadObj.options !== undefined) {
        reqRec.set("options", payloadObj.options);
      }
      reqRec.set("status", "open");
      txApp.save(reqRec);
    } else if (nextState === "working" || nextState === "idle" || nextState === "ended") {
      const openReqs = txApp.findRecordsByFilter(
        "requests",
        'session = {:sid} && status = "open"',
        "",
        100,
        0,
        { sid: sess.id }
      );
      for (let i = 0; i < openReqs.length; i++) {
        openReqs[i].set("status", "closed");
        txApp.save(openReqs[i]);
      }
    }
  });

  if (ignoredArchived) {
    return e.json(200, {
      ok: true,
      ignored: true,
      reason: "project_archived",
      project_id: projectID,
    });
  }

  return e.json(200, {
    ok: true,
    event_id: eventID,
    session_id: sessionID,
    project_id: projectID,
    truncated: trunc.truncated,
    status_interval_min: effectiveIntervalMin,
  });
});

routerAdd("POST", "/api/cote/project/archive", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  let isOwner = false;
  let authNode = null;
  if (e && e.auth) {
    const colName = e.auth.collection().name;
    if (colName === "users") {
      isOwner = true;
    } else if (colName === "nodes") {
      if (e.auth.getBool("revoked")) {
        return e.json(403, { error: "revoked" });
      }
      authNode = e.auth;
    }
  }
  if (!isOwner && !authNode) {
    authNode = util.resolveNodeFromToken(e);
  }
  if (!isOwner && !authNode) {
    return e.json(401, { error: "unauthorized" });
  }

  const body = e.requestInfo().body || {};
  let projectID = "";
  let key = "";
  let targetArchived = true;

  if (isOwner) {
    projectID = String(body.project_id || "").trim();
    if (!projectID) {
      return e.json(400, { error: "project_id_required" });
    }
    targetArchived = body.archived === undefined ? true : Boolean(body.archived);
  } else {
    key = String(body.key || "").trim();
    if (!key) {
      return e.json(400, { error: "key_required" });
    }
    targetArchived = true;
  }

  let found = false;
  let resolvedProjectID = "";
  let sessionsEnded = 0;

  $app.runInTransaction((txApp) => {
    const now = new DateTime();
    let proj = null;

    if (isOwner) {
      try {
        proj = txApp.findRecordById("projects", projectID);
      } catch (_) {
        proj = null;
      }
    } else {
      const wsID = authNode.getString("workspace");
      const matches = txApp.findRecordsByFilter(
        "projects",
        "workspace = {:ws} && key = {:key}",
        "",
        1,
        0,
        { ws: wsID, key: key }
      );
      if (matches && matches.length > 0) {
        proj = matches[0];
      }
      const freshNode = txApp.findRecordById("nodes", authNode.id);
      freshNode.set("last_seen", now);
      txApp.save(freshNode);
    }

    if (!proj) {
      return;
    }

    found = true;
    resolvedProjectID = proj.id;
    proj.set("archived", targetArchived);
    txApp.save(proj);

    if (targetArchived) {
      const sessions = txApp.findRecordsByFilter(
        "sessions",
        "project = {:pid}",
        "",
        500,
        0,
        { pid: proj.id }
      ) || [];
      for (let i = 0; i < sessions.length; i++) {
        const s = sessions[i];
        if (s.getString("state") !== "ended") {
          s.set("state", "ended");
          s.set("last_event_at", now);
          txApp.save(s);
          sessionsEnded++;
        }
        const openReqs = txApp.findRecordsByFilter(
          "requests",
          'session = {:sid} && status = "open"',
          "",
          200,
          0,
          { sid: s.id }
        ) || [];
        for (let j = 0; j < openReqs.length; j++) {
          openReqs[j].set("status", "closed");
          txApp.save(openReqs[j]);
        }
        const pendingMsgs = txApp.findRecordsByFilter(
          "messages",
          'session = {:sid} && (status = "queued" || status = "leased")',
          "",
          200,
          0,
          { sid: s.id }
        ) || [];
        for (let k = 0; k < pendingMsgs.length; k++) {
          pendingMsgs[k].set("status", "cancelled");
          txApp.save(pendingMsgs[k]);
        }
      }
    }
  });

  if (isOwner && !found) {
    return e.json(404, { error: "project_not_found" });
  }

  return e.json(200, {
    found: found,
    project_id: resolvedProjectID,
    archived: found ? targetArchived : false,
    sessions_ended: sessionsEnded,
  });
});

routerAdd("POST", "/api/cote/project/delete", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const projectID = String(body.project_id || "").trim();
  if (!projectID) {
    return e.json(400, { error: "project_id_required" });
  }

  let notFound = false;
  let sessionsDeleted = 0;

  $app.runInTransaction((txApp) => {
    let proj = null;
    try {
      proj = txApp.findRecordById("projects", projectID);
    } catch (_) {
      proj = null;
    }
    if (!proj) {
      notFound = true;
      return;
    }

    while (true) {
      const sessions = txApp.findRecordsByFilter(
        "sessions",
        "project = {:pid}",
        "",
        200,
        0,
        { pid: proj.id }
      ) || [];
      if (sessions.length === 0) {
        break;
      }
      for (let i = 0; i < sessions.length; i++) {
        const s = sessions[i];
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
        sessionsDeleted++;
      }
    }

    txApp.delete(proj);
  });

  if (notFound) {
    return e.json(404, { error: "project_not_found" });
  }

  return e.json(200, {
    deleted: true,
    project_id: projectID,
    sessions_deleted: sessionsDeleted,
  });
});
