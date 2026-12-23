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
  let sensitivityOut = "isolated";

  $app.runInTransaction((txApp) => {
    const now = new DateTime();
    const wsID = node.getString("workspace");
    let defaultSens = "isolated";
    try {
      const wsRec = txApp.findRecordById("workspaces", wsID);
      if (wsRec && wsRec.getString("default_sensitivity") === "standard") {
        defaultSens = "standard";
      }
    } catch (_) {
      defaultSens = "isolated";
    }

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
      sensitivityOut = proj.getString("sensitivity") || "isolated";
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
      proj.set("sensitivity", defaultSens);
      txApp.save(proj);
      projectID = proj.id;
      sensitivityOut = defaultSens;
    const piv = proj.getInt("status_interval_min");
    if (piv >= 5 && piv <= 60) {
      effectiveIntervalMin = piv;
    }
    }

    const freshNode = txApp.findRecordById("nodes", node.id);
    freshNode.set("last_seen", now);
    txApp.save(freshNode);
  });

  return e.json(200, { project_id: projectID, sensitivity: sensitivityOut });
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

  const sent = body.payload && typeof body.payload === "object" ? body.payload : {};
  // In a fixed order: it differs per request, and what is stored of a long payload is its start.
  const payloadObj = {};
  Object.keys(sent).sort().forEach((k) => (payloadObj[k] = sent[k]));
  const trunc = util.truncateJSON(payloadObj, 4096);
  const telemetry = util.extractNodeTelemetry(e, body);

  let eventID = "";
  let requestID = "";
  let sessionID = "";
  let projectID = "";
  let ignoredReason = "";
  let effectiveIntervalMin = 5;
  let wsIDOut = node.getString("workspace");
  let wsNameOut = "";
  let projTitleOut = "";
  let projSensitivityOut = "isolated";
  const nodeMachineOut = node.getString("machine");

  $app.runInTransaction((txApp) => {
    const now = new DateTime();
    const wsID = node.getString("workspace");
    wsIDOut = wsID;
    let defaultSens = "isolated";
    try {
      const wsRec = txApp.findRecordById("workspaces", wsID);
      if (wsRec) {
        wsNameOut = wsRec.getString("name");
        const wiv = wsRec.getInt("status_interval_min");
        if (wiv >= 5 && wiv <= 60) {
          effectiveIntervalMin = wiv;
        }
        if (wsRec.getString("default_sensitivity") === "standard") {
          defaultSens = "standard";
        }
      }
    } catch (_) {
      // default 5 / isolated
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
        projSensitivityOut = proj.getString("sensitivity") || "isolated";
        const piv = proj.getInt("status_interval_min");
        if (piv >= 5 && piv <= 60) {
          effectiveIntervalMin = piv;
        }
        ignoredReason = "project_archived";
        const freshNode = txApp.findRecordById("nodes", node.id);
        freshNode.set("last_seen", now);
        util.applyNodeTelemetry(freshNode, telemetry);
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
      proj.set("sensitivity", defaultSens);
      txApp.save(proj);
    }
    projectID = proj.id;
    projTitleOut = proj.getString("title");
    projSensitivityOut = proj.getString("sensitivity") || "isolated";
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
      const heldMs = Number(body.held_ms) || 0;
      if (heldMs > 0 && require(`${__hooks}/lib/held.js`).superseded(txApp, sess, evType, trunc.value, heldMs)) {
        ignoredReason = "superseded";
        return;
      }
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
    } else if (evType === "turn.end" || evType === "error") {
      // An error ends the turn too: nothing runs until the next prompt.
      nextState = "idle";
    } else if (evType === "question" || evType === "permission.request") {
      nextState = "needs_you";
    } else if (evType === "session.end") {
      nextState = "ended";
    }

    // A background agent can still wait for a permission after the turn has ended.
    const permissionStays =
      evType === "turn.end" &&
      payloadObj.agents_waiting === true &&
      txApp.findRecordsByFilter("requests", 'session = {:sid} && status = "open" && kind = "permission"', "", 1, 0, { sid: sess.id }).length > 0;
    if (permissionStays) {
      nextState = "needs_you";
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
    const portfolio = require(`${__hooks}/lib/portfolio.js`);
    portfolio.guarded(txApp, "recording work", () => portfolio.recordWork(txApp, proj, evType));

    // 5. Update node.last_seen & telemetry
    const freshNode = txApp.findRecordById("nodes", node.id);
    freshNode.set("last_seen", now);
    util.applyNodeTelemetry(freshNode, telemetry);
    txApp.save(freshNode);

    // 6. Side effects: status -> sessions.last_status + projects.status, question/permission -> open request, working/idle/ended -> close open requests
    if (evType === "status" && typeof payloadObj.text === "string") {
      const clippedStatus = clipStr(payloadObj.text, 1000);
      sess.set("last_status", clippedStatus);
      txApp.save(sess);
      proj.set("status", clippedStatus);
      txApp.save(proj);
    }

    if (evType === "heartbeat" && payloadObj.question_done === true) {
      require(`${__hooks}/lib/questions.js`).closeAnswered(txApp, sess, clipStr(payloadObj.text, 2000));
    }
    if (evType === "heartbeat" && payloadObj.permission_done === true) {
      require(`${__hooks}/lib/questions.js`).closePermissions(txApp, sess);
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
      requestID = reqRec.id;
      // Its hook is going to wait, but hears so only after the alerts below. Nobody else may take the answer meanwhile.
      const questions = require(`${__hooks}/lib/questions.js`);
      if (evType === "question" && body.waits === true && !body.held_ms && questions.consoleOpen($app)) {
        questions.markWaiting($app, requestID);
      }
    } else if (permissionStays || nextState === "working" || nextState === "idle" || nextState === "ended") {
      const openReqs = txApp.findRecordsByFilter(
        "requests",
        'session = {:sid} && status = "open"' + (permissionStays ? ' && kind = "question"' : ""),
        "",
        100,
        0,
        { sid: sess.id }
      );
      for (let i = 0; i < openReqs.length; i++) {
        openReqs[i].set("status", "closed");
        txApp.save(openReqs[i]);
      }
      if (nextState === "ended") {
        try {
          const heldClaims = txApp.findRecordsByFilter(
            "claims",
            "session = {:sid}",
            "",
            100,
            0,
            { sid: sess.id }
          ) || [];
          for (let j = 0; j < heldClaims.length; j++) {
            txApp.delete(heldClaims[j]);
          }
        } catch (_) {
          // ignore if claims collection does not exist yet
        }
      }
    }
  });

  if (ignoredReason) {
    return e.json(200, {
      ok: true,
      ignored: true,
      reason: ignoredReason,
      project_id: projectID,
    });
  }

  if (evType === "question" || evType === "permission.request") {
    util.dispatchWebhooks($app, "needs_you", wsIDOut, {
      workspace_id: wsIDOut,
      workspace_name: wsNameOut,
      project_id: projectID,
      project_key: projectKey,
      project_title: projTitleOut,
      session_id: sessionID,
      node_id: node.id,
      machine: nodeMachineOut,
      event_type: evType,
      summary: clipStr(payloadObj.text || payloadObj.summary || "", 500),
    });
  } else if (evType === "error") {
    util.dispatchWebhooks($app, "error", wsIDOut, {
      workspace_id: wsIDOut,
      workspace_name: wsNameOut,
      project_id: projectID,
      project_key: projectKey,
      project_title: projTitleOut,
      session_id: sessionID,
      node_id: node.id,
      machine: nodeMachineOut,
      event_type: evType,
      summary: clipStr(payloadObj.text || payloadObj.message || payloadObj.error || "", 500),
    });
  }

  const reply = {
    ok: true,
    event_id: eventID,
    session_id: sessionID,
    project_id: projectID,
    sensitivity: projSensitivityOut,
    truncated: trunc.truncated,
    status_interval_min: effectiveIntervalMin,
  };
  if (evType === "question") {
    reply.request_id = requestID;
    reply.console_open = require(`${__hooks}/lib/questions.js`).consoleOpen($app);
  }
  return e.json(200, reply);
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

  if (found) {
    const actor = isOwner ? util.actorLabel(e) : ("node:" + (authNode.getString("machine") || authNode.id));
    util.writeAudit(
      $app,
      targetArchived ? "project.archive" : "project.unarchive",
      actor,
      resolvedProjectID,
      "sessions_ended=" + sessionsEnded
    );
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
  const keepHistory = body.keep_history === true;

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
    require(`${__hooks}/lib/portfolio.js`).projectDeleted(
      txApp, util, proj.getString("workspace"), proj.getString("key"), proj.getString("title"), keepHistory
    );
  });

  if (notFound) {
    return e.json(404, { error: "project_not_found" });
  }

  util.writeAudit($app, "project.delete", util.actorLabel(e), projectID, "sessions_deleted=" + sessionsDeleted);

  return e.json(200, {
    deleted: true,
    project_id: projectID,
    sessions_deleted: sessionsDeleted,
  });
});

routerAdd("POST", "/api/cote/workspace/delete", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const workspaceID = String(body.workspace_id || "").trim();
  const confirmName = String(body.confirm_name || "");
  const force = body.force === true;
  const keepHistory = body.keep_history === true;

  if (!workspaceID) {
    return e.json(400, { error: "workspace_id_required" });
  }

  let status = 500;
  let resp = { error: "workspace_delete_failed" };
  let wsNameOut = "";

  $app.runInTransaction((txApp) => {
    let ws = null;
    try {
      ws = txApp.findRecordById("workspaces", workspaceID);
    } catch (_) {
      ws = null;
    }
    if (!ws) {
      status = 404;
      resp = { error: "workspace_not_found" };
      return;
    }

    wsNameOut = ws.getString("name");
    if (confirmName !== wsNameOut) {
      status = 400;
      resp = { error: "confirm_name_mismatch" };
      return;
    }

    if (!force) {
      const activeProjects = txApp.findRecordsByFilter(
        "projects",
        "workspace = {:ws} && archived = false",
        "",
        1,
        0,
        { ws: ws.id }
      ) || [];
      if (activeProjects.length > 0) {
        status = 409;
        resp = { error: "workspace_has_active_projects" };
        return;
      }
    }

    const portfolio = require(`${__hooks}/lib/portfolio.js`);
    const deleteSessionChildren = (sessID) => {
      const cols = ["messages", "requests", "events"];
      for (let c = 0; c < cols.length; c++) {
        while (true) {
          const recs = txApp.findRecordsByFilter(
            cols[c],
            "session = {:sid}",
            "",
            200,
            0,
            { sid: sessID }
          ) || [];
          if (recs.length === 0) break;
          for (let j = 0; j < recs.length; j++) {
            txApp.delete(recs[j]);
          }
        }
      }
    };

    // 1. Delete workspace webhooks
    while (true) {
      const webhooks = txApp.findRecordsByFilter(
        "alert_webhooks",
        "workspace = {:ws}",
        "",
        200,
        0,
        { ws: ws.id }
      ) || [];
      if (webhooks.length === 0) break;
      for (let i = 0; i < webhooks.length; i++) {
        txApp.delete(webhooks[i]);
      }
    }

    // 2. Delete all projects and their sessions (+ messages/requests/events)
    while (true) {
      const projects = txApp.findRecordsByFilter(
        "projects",
        "workspace = {:ws}",
        "",
        200,
        0,
        { ws: ws.id }
      ) || [];
      if (projects.length === 0) break;
      for (let i = 0; i < projects.length; i++) {
        const p = projects[i];
        while (true) {
          const sessions = txApp.findRecordsByFilter(
            "sessions",
            "project = {:pid}",
            "",
            200,
            0,
            { pid: p.id }
          ) || [];
          if (sessions.length === 0) break;
          for (let sIdx = 0; sIdx < sessions.length; sIdx++) {
            deleteSessionChildren(sessions[sIdx].id);
            txApp.delete(sessions[sIdx]);
          }
        }
        txApp.delete(p);
        if (keepHistory) {
          portfolio.projectDeleted(txApp, util, ws.id, p.getString("key"), p.getString("title"), true);
        }
      }
    }
    portfolio.workspaceDeleted(txApp, ws.id, wsNameOut, keepHistory);

    // 3. Delete all nodes and any remaining sessions attached to them
    while (true) {
      const nodes = txApp.findRecordsByFilter(
        "nodes",
        "workspace = {:ws}",
        "",
        200,
        0,
        { ws: ws.id }
      ) || [];
      if (nodes.length === 0) break;
      for (let i = 0; i < nodes.length; i++) {
        const n = nodes[i];
        while (true) {
          const sessions = txApp.findRecordsByFilter(
            "sessions",
            "node = {:nid}",
            "",
            200,
            0,
            { nid: n.id }
          ) || [];
          if (sessions.length === 0) break;
          for (let sIdx = 0; sIdx < sessions.length; sIdx++) {
            deleteSessionChildren(sessions[sIdx].id);
            txApp.delete(sessions[sIdx]);
          }
        }
        txApp.delete(n);
      }
    }

    // 4. Delete workspace
    txApp.delete(ws);

    status = 200;
    resp = { ok: true };
  });

  if (status === 200) {
    util.writeAudit($app, "workspace.delete", util.actorLabel(e), workspaceID, "name=" + wsNameOut + " force=" + force);
  }

  return e.json(status, resp);
});

routerAdd("GET", "/api/cote/sessions", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  let isOwner = false;
  let authNode = null;

  if (e && e.auth) {
    const colName = e.auth.collection().name;
    if (colName === "users") {
      isOwner = true;
    } else if (colName === "nodes") {
      if (e.auth.getBool("revoked")) {
        return e.json(401, { error: "node_revoked" });
      }
      authNode = e.auth;
    }
  }
  if (!isOwner && !authNode) {
    try {
      authNode = util.resolveNodeFromToken(e);
    } catch (_) {
      return e.json(401, { error: "node_revoked" });
    }
  }
  if (!isOwner && !authNode) {
    return e.json(401, { error: "unauthorized" });
  }

  let filterWorkspaceID = "";
  if (authNode) {
    // STRICTLY scoped to node.workspace
    filterWorkspaceID = authNode.getString("workspace");
  } else {
    const rawWs = String(e.request.url.query().get("workspace") || "").trim();
    if (rawWs) {
      const allWs = $app.findRecordsByFilter("workspaces", "id != ''", "", 500, 0) || [];
      const lowerWs = rawWs.toLowerCase();
      let matched = null;
      for (let i = 0; i < allWs.length; i++) {
        if (allWs[i].id === rawWs || allWs[i].getString("name").toLowerCase() === lowerWs) {
          matched = allWs[i];
          break;
        }
      }
      if (!matched) {
        return e.json(200, { sessions: [] });
      }
      filterWorkspaceID = matched.id;
    }
  }

  const wsByID = {};
  const allWorkspaces = $app.findRecordsByFilter("workspaces", "id != ''", "", 500, 0) || [];
  for (let i = 0; i < allWorkspaces.length; i++) {
    wsByID[allWorkspaces[i].id] = allWorkspaces[i].getString("name");
  }

  const projByID = {};
  const allProjects = $app.findRecordsByFilter("projects", "id != ''", "", 500, 0) || [];
  for (let i = 0; i < allProjects.length; i++) {
    projByID[allProjects[i].id] = allProjects[i];
  }

  const nodeByID = {};
  const allNodes = $app.findRecordsByFilter("nodes", "id != ''", "", 500, 0) || [];
  for (let i = 0; i < allNodes.length; i++) {
    nodeByID[allNodes[i].id] = allNodes[i];
  }

  const openReqBySession = {};
  const openReqs = $app.findRecordsByFilter("requests", 'status = "open"', "-@rowid", 500, 0) || [];
  for (let i = 0; i < openReqs.length; i++) {
    const r = openReqs[i];
    const sid = r.getString("session");
    if (!openReqBySession[sid]) {
      let opts = null;
      try {
        const rawOpts = r.getString("options");
        if (rawOpts) opts = JSON.parse(rawOpts);
      } catch (_) {
        opts = null;
      }
      openReqBySession[sid] = {
        id: r.id,
        kind: r.getString("kind"),
        summary: r.getString("summary"),
        options: opts,
      };
    }
  }

  const activeSessions = $app.findRecordsByFilter("sessions", 'state != "ended"', "-last_event_at", 500, 0) || [];
  const out = [];
  for (let i = 0; i < activeSessions.length; i++) {
    const s = activeSessions[i];
    const pid = s.getString("project");
    const nid = s.getString("node");
    const proj = projByID[pid];
    const n = nodeByID[nid];
    const wsID = proj ? proj.getString("workspace") : (n ? n.getString("workspace") : "");
    if (filterWorkspaceID && wsID !== filterWorkspaceID) {
      continue;
    }
    const row = {
      id: s.id,
      project_id: pid,
      project_key: proj ? proj.getString("key") : "",
      project_title: proj ? proj.getString("title") : "",
      workspace_id: wsID,
      workspace_name: wsByID[wsID] || "",
      node_id: nid,
      machine: n ? n.getString("machine") : "",
      node_label: n ? n.getString("label") : "",
      harness: n ? n.getString("harness") : "",
      mode_cap: n ? n.getString("mode_cap") : "",
      state: s.getString("state"),
      last_event_at: s.getString("last_event_at"),
      open_request: openReqBySession[s.id] || null,
    };
    if (isOwner) {
      row.last_status = s.getString("last_status");
    }
    out.push(row);
  }

  if (isOwner && e.request.url.query().get("console") === "1") {
    require(`${__hooks}/lib/questions.js`).markConsole($app);
  }

  // console: 1 tells `cote console` that /api/cote/message understands `expect`.
  return e.json(200, isOwner ? { sessions: out, console: 1 } : { sessions: out });
});
