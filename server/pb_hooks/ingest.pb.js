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
      if (body.status !== undefined) {
        proj.set("status", clipStr(body.status, 1000));
        txApp.save(proj);
      }
      projectID = proj.id;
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

  $app.runInTransaction((txApp) => {
    const now = new DateTime();
    const wsID = node.getString("workspace");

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

  return e.json(200, {
    ok: true,
    event_id: eventID,
    session_id: sessionID,
    project_id: projectID,
    truncated: trunc.truncated,
  });
});
