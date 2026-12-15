/// <reference path="../pb_data/types.d.ts" />

// v1.1.0-beta.1 opt-in inter-session collaboration routes.
// All new collections (rooms, room_members, room_cursors, room_messages) have
// OWNER_RULE-only collection rules; nodes access chat strictly through these
// checked /api/cote/chat/* and /api/cote/peers routes.

routerAdd("GET", "/api/cote/chat/rooms", (e) => {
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
    const proj = resolved.proj;
    const sess = resolved.sess;
    const wsID = node.getString("workspace");

    h.ensureGeneralRoom(txApp, wsID);

    const allRooms = txApp.findRecordsByFilter(
      "rooms",
      "workspace = {:ws} && archived = false",
      "name",
      100,
      0,
      { ws: wsID }
    ) || [];

    const out = [];
    for (let i = 0; i < allRooms.length; i++) {
      const r = allRooms[i];
      if (!h.canAccessRoom(txApp, r, node, proj, sess)) continue;
      const cur = h.getCursorSeq(txApp, r.id, node.id, proj.id);
      const lastSeq = r.getInt("last_seq");
      const unread = lastSeq > cur.seq ? lastSeq - cur.seq : 0;
      out.push({
        id: r.id,
        name: r.getString("name"),
        kind: r.getString("kind"),
        policy: r.getString("policy"),
        last_seq: lastSeq,
        turn_budget: r.getInt("turn_budget") || 15,
        turns_used: r.getInt("turns_used"),
        last_read_seq: cur.seq,
        unread: unread,
      });
    }

    resp = { rooms: out };
  });

  return e.json(status, resp);
});

routerAdd("GET", "/api/cote/chat/messages", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const q = e.request.url.query();
  const roomRef = String(q.get("room") || "general").trim();
  const projectKey = String(q.get("project_key") || "").trim();
  const sessionID = String(q.get("session_id") || "").trim();
  const rawSince = String(q.get("since") || "").trim();
  const unreadOnly = String(q.get("unread") || "") === "1" || String(q.get("unread") || "") === "true";
  const ackRead = String(q.get("ack_read") || "") === "1" || String(q.get("ack_read") || "") === "true";
  let limit = parseInt(String(q.get("limit") || "50"), 10);
  if (isNaN(limit) || limit < 1) limit = 50;
  if (limit > 100) limit = 100;

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    const resolved = h.resolveLiveStandardSession(txApp, node, sessionID, projectKey);
    if (resolved.status !== 200) {
      status = resolved.status;
      resp = { error: resolved.error };
      return;
    }
    const proj = resolved.proj;
    const sess = resolved.sess;
    const wsID = node.getString("workspace");

    if (roomRef === "general" || roomRef === "#general") {
      h.ensureGeneralRoom(txApp, wsID);
    }

    const room = h.findRoomForWorkspace(txApp, wsID, roomRef);
    if (!room || !h.canAccessRoom(txApp, room, node, proj, sess)) {
      status = 404;
      resp = { error: "room_not_found" };
      return;
    }

    const cur = h.getCursorSeq(txApp, room.id, node.id, proj.id);
    let sinceSeq = 0;
    if (rawSince !== "") {
      const parsed = parseInt(rawSince, 10);
      if (!isNaN(parsed) && parsed >= 0) sinceSeq = parsed;
    } else if (unreadOnly) {
      sinceSeq = cur.seq;
    }

    const msgs = txApp.findRecordsByFilter(
      "room_messages",
      'room = {:room} && status = "published" && seq > {:since}',
      "+seq",
      limit,
      0,
      { room: room.id, since: sinceSeq }
    ) || [];

    const out = [];
    let maxSeq = cur.seq;
    for (let i = 0; i < msgs.length; i++) {
      const m = msgs[i];
      const s = m.getInt("seq");
      if (s > maxSeq) maxSeq = s;
      out.push(h.serializeMessage(m));
    }

    if (ackRead && maxSeq > cur.seq) {
      if (cur.rec) {
        cur.rec.set("last_read_seq", maxSeq);
        txApp.save(cur.rec);
      } else {
        const curCol = txApp.findCollectionByNameOrId("room_cursors");
        const newCur = new Record(curCol);
        newCur.set("room", room.id);
        newCur.set("node", node.id);
        newCur.set("project", proj.id);
        newCur.set("last_read_seq", maxSeq);
        txApp.save(newCur);
      }
    }

    resp = {
      room: {
        id: room.id,
        name: room.getString("name"),
        kind: room.getString("kind"),
        policy: room.getString("policy"),
        last_seq: room.getInt("last_seq"),
      },
      last_read_seq: ackRead ? maxSeq : cur.seq,
      messages: out,
    };
  });

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/chat/send", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const roomRef = String(body.room || "general").trim();
  const projectKey = String(body.project_key || "").trim();
  const sessionID = String(body.session_id || "").trim();
  const kind = String(body.kind || "note").trim();
  const allowedKinds = ["note", "ask", "answer"];
  if (!allowedKinds.includes(kind)) {
    return e.json(400, { error: "invalid_kind" });
  }

  const rawText = String(body.body || "").trim();
  if (!rawText) {
    return e.json(400, { error: "body_required" });
  }
  const clippedBody = h.util.sliceUTF8(rawText, 4000);

  let status = 200;
  let resp = {};
  let auditTarget = "";
  let auditDetail = "";
  let retryAfter = 0;

  $app.runInTransaction((txApp) => {
    const resolved = h.resolveLiveStandardSession(txApp, node, sessionID, projectKey);
    if (resolved.status !== 200) {
      status = resolved.status;
      resp = { error: resolved.error };
      return;
    }
    const proj = resolved.proj;
    const sess = resolved.sess;
    const wsID = node.getString("workspace");

    if (roomRef === "general" || roomRef === "#general") {
      h.ensureGeneralRoom(txApp, wsID);
    }

    const room = h.findRoomForWorkspace(txApp, wsID, roomRef);
    if (!room || !h.canAccessRoom(txApp, room, node, proj, sess)) {
      status = 404;
      resp = { error: "room_not_found" };
      return;
    }

    const rl = h.checkChatRateLimit($app, node.id, room.id);
    if (!rl.ok) {
      status = 429;
      retryAfter = rl.retryAfter;
      resp = { error: "rate_limited", retry_after: rl.retryAfter };
      return;
    }

    const policy = room.getString("policy");
    if (policy === "paused") {
      status = 409;
      resp = { error: "room_paused" };
      return;
    }

    const budget = room.getInt("turn_budget") || 15;
    let turnsUsed = room.getInt("turns_used");
    let seq = 0;
    let msgStatus = "pending";
    let autoPaused = false;

    if (policy === "open") {
      if (turnsUsed >= budget) {
        room.set("policy", "paused");
        txApp.save(room);
        status = 409;
        resp = { error: "room_paused" };
        return;
      }
      seq = room.getInt("last_seq") + 1;
      turnsUsed += 1;
      room.set("last_seq", seq);
      room.set("turns_used", turnsUsed);
      if (turnsUsed >= budget) {
        room.set("policy", "paused");
        autoPaused = true;
      }
      txApp.save(room);
      msgStatus = "published";
    }

    const now = new DateTime();
    const msgCol = txApp.findCollectionByNameOrId("room_messages");
    const msg = new Record(msgCol);
    msg.set("room", room.id);
    msg.set("seq", seq);
    msg.set("sender_type", "agent");
    msg.set("sender_session", sess.id);
    msg.set("sender_project", proj.id);
    msg.set("sender_label", h.computeSenderLabel(node, proj));
    msg.set("kind", kind);
    msg.set("body", clippedBody);
    msg.set("status", msgStatus);
    msg.set("at", now);
    txApp.save(msg);

    auditTarget = msg.id;
    auditDetail = `room=${room.getString("name")} kind=${kind} status=${msgStatus} seq=${seq}`;
    resp = {
      ok: true,
      message: h.serializeMessage(msg),
      auto_paused: autoPaused,
    };
  });

  if (retryAfter > 0) {
    e.response.header().set("Retry-After", String(retryAfter));
  }
  if (status === 200 && auditTarget) {
    h.util.writeAudit($app, "chat.send", h.util.actorLabel(e), auditTarget, auditDetail);
  }
  return e.json(status, resp);
});

routerAdd("GET", "/api/cote/peers", (e) => {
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
    const stdProjects = txApp.findRecordsByFilter(
      "projects",
      'workspace = {:ws} && archived = false && sensitivity = "standard"',
      "",
      500,
      0,
      { ws: wsID }
    ) || [];
    const projByID = {};
    for (let i = 0; i < stdProjects.length; i++) {
      projByID[stdProjects[i].id] = stdProjects[i];
    }

    const wsNodes = txApp.findRecordsByFilter(
      "nodes",
      "workspace = {:ws} && revoked = false",
      "",
      500,
      0,
      { ws: wsID }
    ) || [];
    const nodeByID = {};
    for (let i = 0; i < wsNodes.length; i++) {
      nodeByID[wsNodes[i].id] = wsNodes[i];
    }

    const activeSessions = txApp.findRecordsByFilter(
      "sessions",
      'state != "ended"',
      "-last_event_at",
      500,
      0
    ) || [];

    const peers = [];
    for (let i = 0; i < activeSessions.length; i++) {
      const s = activeSessions[i];
      const p = projByID[s.getString("project")];
      const n = nodeByID[s.getString("node")];
      if (!p || !n) continue;
      peers.push({
        session_id: s.id,
        project_id: p.id,
        project_key: p.getString("key"),
        project_title: p.getString("title"),
        node_id: n.id,
        machine: n.getString("label") || n.getString("machine"),
        harness: n.getString("harness"),
        state: s.getString("state"),
        last_status: s.getString("last_status"),
        last_event_at: s.getString("last_event_at"),
        is_self: s.id === resolved.sess.id,
      });
    }

    resp = { peers: peers };
  });

  return e.json(status, resp);
});

routerAdd("GET", "/api/cote/chat/overview", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const q = e.request.url.query();
  const filterWs = String(q.get("workspace") || "").trim();
  const selectedRoomID = String(q.get("room") || "").trim();

  let resp = {};

  $app.runInTransaction((txApp) => {
    const workspaces = txApp.findRecordsByFilter("workspaces", "id != ''", "name", 200, 0) || [];
    const wsByID = {};
    for (let i = 0; i < workspaces.length; i++) {
      const w = workspaces[i];
      wsByID[w.id] = {
        id: w.id,
        name: w.getString("name"),
        color: w.getString("color"),
      };
      h.ensureGeneralRoom(txApp, w.id);
    }

    const roomsFilter = filterWs ? "workspace = {:ws} && archived = false" : "archived = false";
    const rooms = txApp.findRecordsByFilter(
      "rooms",
      roomsFilter,
      "name",
      200,
      0,
      filterWs ? { ws: filterWs } : {}
    ) || [];

    const pendingCounts = {};
    const pendingMsgs = txApp.findRecordsByFilter(
      "room_messages",
      'status = "pending"',
      "",
      500,
      0
    ) || [];
    for (let i = 0; i < pendingMsgs.length; i++) {
      const rid = pendingMsgs[i].getString("room");
      pendingCounts[rid] = (pendingCounts[rid] || 0) + 1;
    }

    const roomList = [];
    for (let i = 0; i < rooms.length; i++) {
      const r = rooms[i];
      const ws = wsByID[r.getString("workspace")] || { id: r.getString("workspace"), name: "", color: "" };
      roomList.push({
        id: r.id,
        workspace_id: ws.id,
        workspace_name: ws.name,
        workspace_color: ws.color,
        name: r.getString("name"),
        kind: r.getString("kind"),
        policy: r.getString("policy"),
        last_seq: r.getInt("last_seq"),
        turn_budget: r.getInt("turn_budget") || 15,
        turns_used: r.getInt("turns_used"),
        pending_count: pendingCounts[r.id] || 0,
      });
    }

    let activeRoomID = selectedRoomID;
    if (!activeRoomID && roomList.length > 0) {
      activeRoomID = roomList[0].id;
    }

    const messages = [];
    if (activeRoomID) {
      const recs = txApp.findRecordsByFilter(
        "room_messages",
        'room = {:room} && status != "rejected"',
        "+at",
        150,
        0,
        { room: activeRoomID }
      ) || [];
      for (let i = 0; i < recs.length; i++) {
        messages.push(h.serializeMessage(recs[i]));
      }
    }

    resp = {
      rooms: roomList,
      active_room_id: activeRoomID,
      messages: messages,
      total_pending: pendingMsgs.length,
    };
  });

  return e.json(200, resp);
});

routerAdd("POST", "/api/cote/chat/room", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const roomID = String(body.room_id || "").trim();
  if (!roomID) {
    return e.json(400, { error: "room_id_required" });
  }

  let status = 200;
  let resp = {};
  let auditDetail = "";

  $app.runInTransaction((txApp) => {
    let room;
    try {
      room = txApp.findRecordById("rooms", roomID);
    } catch (_) {
      status = 404;
      resp = { error: "room_not_found" };
      return;
    }

    const changes = [];
    if (body.policy !== undefined) {
      const p = String(body.policy).trim();
      if (!["moderated", "open", "paused"].includes(p)) {
        status = 400;
        resp = { error: "invalid_policy" };
        return;
      }
      room.set("policy", p);
      changes.push(`policy=${p}`);
    }
    if (body.reset_turns === true) {
      room.set("turns_used", 0);
      changes.push("turns_used=0");
    }
    if (body.turn_budget !== undefined) {
      const tb = parseInt(String(body.turn_budget), 10);
      if (isNaN(tb) || tb < 1 || tb > 100) {
        status = 400;
        resp = { error: "invalid_turn_budget" };
        return;
      }
      room.set("turn_budget", tb);
      changes.push(`turn_budget=${tb}`);
      if (room.getInt("turns_used") >= tb) {
        room.set("policy", "paused");
        changes.push("auto_paused=true");
      }
    }
    if (body.archived !== undefined) {
      room.set("archived", Boolean(body.archived));
      changes.push(`archived=${Boolean(body.archived)}`);
    }

    txApp.save(room);
    auditDetail = changes.join(" ");
    resp = {
      ok: true,
      room: {
        id: room.id,
        name: room.getString("name"),
        policy: room.getString("policy"),
        turn_budget: room.getInt("turn_budget"),
        turns_used: room.getInt("turns_used"),
        last_seq: room.getInt("last_seq"),
        archived: room.getBool("archived"),
      },
    };
  });

  if (status === 200) {
    h.util.writeAudit($app, "chat.room_policy", h.util.actorLabel(e), roomID, auditDetail);
  }
  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/chat/moderate", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const msgID = String(body.message_id || "").trim();
  const decision = String(body.decision || "").trim();
  if (!msgID || (decision !== "approve" && decision !== "reject")) {
    return e.json(400, { error: "invalid_moderation_request" });
  }

  let status = 200;
  let resp = {};
  let auditDetail = "";

  $app.runInTransaction((txApp) => {
    let msg;
    try {
      msg = txApp.findRecordById("room_messages", msgID);
    } catch (_) {
      status = 404;
      resp = { error: "message_not_found" };
      return;
    }
    if (msg.getString("status") !== "pending") {
      status = 409;
      resp = { error: "message_not_pending" };
      return;
    }

    const room = txApp.findRecordById("rooms", msg.getString("room"));
    let autoPaused = false;

    if (decision === "approve") {
      const nextSeq = room.getInt("last_seq") + 1;
      const nextTurns = room.getInt("turns_used") + 1;
      const budget = room.getInt("turn_budget") || 15;
      room.set("last_seq", nextSeq);
      room.set("turns_used", nextTurns);
      if (nextTurns >= budget) {
        room.set("policy", "paused");
        autoPaused = true;
      }
      txApp.save(room);

      msg.set("seq", nextSeq);
      msg.set("status", "published");
      txApp.save(msg);
      auditDetail = `decision=approve room=${room.getString("name")} seq=${nextSeq}`;
    } else {
      msg.set("status", "rejected");
      txApp.save(msg);
      auditDetail = `decision=reject room=${room.getString("name")}`;
    }

    resp = {
      ok: true,
      message: h.serializeMessage(msg),
      auto_paused: autoPaused,
    };
  });

  if (status === 200) {
    h.util.writeAudit($app, "chat.moderate", h.util.actorLabel(e), msgID, auditDetail);
  }
  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/chat/owner-send", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const roomID = String(body.room_id || "").trim();
  const rawText = String(body.body || "").trim();
  const kind = String(body.kind || "note").trim();
  if (!roomID || !rawText) {
    return e.json(400, { error: "room_id_and_body_required" });
  }
  if (!["note", "ask", "answer"].includes(kind)) {
    return e.json(400, { error: "invalid_kind" });
  }
  const clippedBody = h.util.sliceUTF8(rawText, 4000);

  let status = 200;
  let resp = {};
  let msgID = "";

  $app.runInTransaction((txApp) => {
    let room;
    try {
      room = txApp.findRecordById("rooms", roomID);
    } catch (_) {
      status = 404;
      resp = { error: "room_not_found" };
      return;
    }

    const nextSeq = room.getInt("last_seq") + 1;
    room.set("last_seq", nextSeq);
    room.set("turns_used", 0);
    if (body.unpause === true && room.getString("policy") === "paused") {
      const targetPolicy = String(body.unpause_policy || "moderated").trim();
      room.set("policy", targetPolicy === "open" ? "open" : "moderated");
    }
    txApp.save(room);

    const msgCol = txApp.findCollectionByNameOrId("room_messages");
    const msg = new Record(msgCol);
    msg.set("room", room.id);
    msg.set("seq", nextSeq);
    msg.set("sender_type", "owner");
    msg.set("sender_label", "Owner");
    msg.set("kind", kind);
    msg.set("body", clippedBody);
    msg.set("status", "published");
    msg.set("at", new DateTime());
    txApp.save(msg);

    msgID = msg.id;
    resp = {
      ok: true,
      message: h.serializeMessage(msg),
      room_policy: room.getString("policy"),
      turns_used: 0,
    };
  });

  if (status === 200 && msgID) {
    h.util.writeAudit($app, "chat.send", h.util.actorLabel(e), msgID, `owner room=${roomID}`);
  }
  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/project/sensitivity", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const projectID = String(body.project_id || "").trim();
  const sens = String(body.sensitivity || "").trim();
  const redactHistory = body.redact_history === true;

  if (!projectID || (sens !== "isolated" && sens !== "standard")) {
    return e.json(400, { error: "invalid_sensitivity_request" });
  }

  let status = 200;
  let resp = {};
  let removedMembers = 0;
  let removedCursors = 0;
  let redactedMessages = 0;

  $app.runInTransaction((txApp) => {
    let proj;
    try {
      proj = txApp.findRecordById("projects", projectID);
    } catch (_) {
      status = 404;
      resp = { error: "project_not_found" };
      return;
    }

    proj.set("sensitivity", sens);
    txApp.save(proj);

    if (sens === "isolated") {
      const members = txApp.findRecordsByFilter("room_members", "project = {:p}", "", 500, 0, { p: projectID }) || [];
      for (let i = 0; i < members.length; i++) {
        txApp.delete(members[i]);
        removedMembers++;
      }
      const cursors = txApp.findRecordsByFilter("room_cursors", "project = {:p}", "", 500, 0, { p: projectID }) || [];
      for (let i = 0; i < cursors.length; i++) {
        txApp.delete(cursors[i]);
        removedCursors++;
      }
      if (redactHistory) {
        const msgs = txApp.findRecordsByFilter("room_messages", "sender_project = {:p}", "", 500, 0, { p: projectID }) || [];
        for (let i = 0; i < msgs.length; i++) {
          msgs[i].set("body", "[redacted]");
          msgs[i].set("sender_label", "[redacted project]");
          txApp.save(msgs[i]);
          redactedMessages++;
        }
      }
    }

    resp = {
      ok: true,
      project_id: projectID,
      sensitivity: sens,
      removed_members: removedMembers,
      removed_cursors: removedCursors,
      redacted_messages: redactedMessages,
    };
  });

  if (status === 200) {
    h.util.writeAudit(
      $app,
      "project.sensitivity_change",
      h.util.actorLabel(e),
      projectID,
      `sensitivity=${sens} redact=${redactHistory} redacted=${redactedMessages}`
    );
  }
  return e.json(status, resp);
});
