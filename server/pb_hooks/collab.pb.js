/// <reference path="../pb_data/types.d.ts" />

// Opt-in inter-session collaboration routes (since 1.1).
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
      const unread = lastSeq > cur.seq
        ? txApp.countRecords("room_messages", h.messagesAfterExp(r.id, cur.seq, node.id, proj.id, true))
        : 0;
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

    // --unread leaves out this machine's own posts in this project; a full read shows them.
    const msgs = arrayOf(new Record());
    txApp.recordQuery("room_messages")
      .andWhere(h.messagesAfterExp(room.id, sinceSeq, node.id, proj.id, unreadOnly && rawSince === ""))
      .orderBy("seq ASC")
      .limit(limit)
      .all(msgs);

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
  const allowedKinds = ["note", "ask", "answer", "handoff", "review", "action"];
  if (!allowedKinds.includes(kind)) {
    return e.json(400, { error: "invalid_kind" });
  }
  const isActionKind = kind === "handoff" || kind === "review" || kind === "action";

  const rawText = String(body.body || "").trim();
  if (!rawText) {
    return e.json(400, { error: "body_required" });
  }
  if (h.util.hasSecretPattern(rawText)) {
    return e.json(400, { error: "secret_rejected" });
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

    const mentionRes = h.validateMentions(txApp, room.id, body.mentions);
    if (!mentionRes.ok) {
      status = 400;
      resp = { error: mentionRes.error };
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

    // Action/handoff/review cards ALWAYS require owner approval during beta (even in open rooms).
    if (policy === "open" && !isActionKind) {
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
    if (mentionRes.ids.length > 0) {
      msg.set("mentions", mentionRes.ids);
    }
    msg.set("kind", kind);
    msg.set("body", clippedBody);
    msg.set("status", msgStatus);
    if (isActionKind) {
      msg.set("action_status", "open");
    }
    // Never accept node-submitted signature fields.
    msg.set("sig_version", "");
    msg.set("sig_key_id", "");
    msg.set("sig_nonce", "");
    msg.set("sig_at", 0);
    msg.set("sig_expires", 0);
    msg.set("signature", "");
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

routerAdd("GET", "/api/cote/chat/members", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  let isOwner = false;
  let authNode = null;
  if (e && e.auth) {
    const cn = e.auth.collection().name;
    if (cn === "users") isOwner = true;
    else if (cn === "nodes" && !e.auth.getBool("revoked")) authNode = e.auth;
  }
  if (!isOwner && !authNode) {
    try {
      authNode = h.util.resolveNodeFromToken(e);
    } catch (_) {
      return e.json(401, { error: "node_revoked" });
    }
  }
  if (!isOwner && !authNode) {
    return e.json(401, { error: "unauthorized" });
  }

  const q = e.request.url.query();
  const roomRef = String(q.get("room") || "").trim();
  const projectKey = String(q.get("project_key") || "").trim();
  const sessionID = String(q.get("session_id") || "").trim();
  if (!roomRef) {
    return e.json(400, { error: "room_required" });
  }

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    let room = null;
    if (isOwner) {
      try {
        room = txApp.findRecordById("rooms", roomRef);
      } catch (_) {
        room = null;
      }
      if (!room) {
        status = 404;
        resp = { error: "room_not_found" };
        return;
      }
    } else {
      const resolved = h.resolveLiveStandardSession(txApp, authNode, sessionID, projectKey);
      if (resolved.status !== 200) {
        status = resolved.status;
        resp = { error: resolved.error };
        return;
      }
      room = h.findRoomForWorkspace(txApp, authNode.getString("workspace"), roomRef);
      if (!room || !h.canAccessRoom(txApp, room, authNode, resolved.proj, resolved.sess)) {
        status = 404;
        resp = { error: "room_not_found" };
        return;
      }
    }
    resp = { room_id: room.id, members: h.listRoomMembers(txApp, room.id) };
  });

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/chat/action", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  const node = h.util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const msgID = String(body.message_id || "").trim();
  const projectKey = String(body.project_key || "").trim();
  const sessionID = String(body.session_id || "").trim();
  const act = String(body.action || "").trim();
  // "view" returns the card unchanged so the CLI can verify its approval before acting.
  if (!msgID || !["view", "claim", "done", "cancel"].includes(act)) {
    return e.json(400, { error: "invalid_action_request" });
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
    let msg;
    try {
      msg = txApp.findRecordById("room_messages", msgID);
    } catch (_) {
      status = 404;
      resp = { error: "message_not_found" };
      return;
    }
    // Room access first, so nothing about messages in other rooms is revealed.
    let room = null;
    try {
      room = txApp.findRecordById("rooms", msg.getString("room"));
    } catch (_) {
      room = null;
    }
    if (!room || !h.canAccessRoom(txApp, room, node, resolved.proj, resolved.sess)) {
      status = 404;
      resp = { error: "message_not_found" };
      return;
    }
    if (msg.getString("status") !== "published") {
      status = 409;
      resp = { error: "message_not_published" };
      return;
    }
    const kind = msg.getString("kind");
    if (!["handoff", "review", "action"].includes(kind)) {
      status = 400;
      resp = { error: "not_an_action_card" };
      return;
    }

    const curStatus = msg.getString("action_status") || "open";
    const curClaimer = msg.getString("claimed_by_session");
    const mine = curStatus === "claimed" && curClaimer === resolved.sess.id;
    // A claim whose session was deleted has no claimer left: anyone may claim or cancel it.
    const orphaned = curStatus === "claimed" && !curClaimer;
    if (act === "view") {
      // no change
    } else if (curStatus === "done" || curStatus === "cancelled") {
      status = 409;
      resp = { error: "card_closed", action_status: curStatus };
      return;
    } else if (typeof body.expected_body !== "string" || body.expected_body !== msg.getString("body")) {
      // Change only the exact card the caller verified (its text may have changed, e.g. redacted).
      status = 409;
      resp = { error: "card_changed" };
      return;
    } else if (act === "claim") {
      if (curStatus !== "open" && !orphaned) {
        status = 409;
        resp = { error: "already_claimed", action_status: curStatus, claimed_by_label: msg.getString("claimed_by_label") };
        return;
      }
      msg.set("action_status", "claimed");
      msg.set("claimed_by_session", resolved.sess.id);
      msg.set("claimed_by_label", h.computeSenderLabel(node, resolved.proj));
      txApp.save(msg);
    } else {
      // done: only the session that claimed it. cancel: an open card, or your own claim.
      if (!mine && (act === "done" || (curStatus === "claimed" && !orphaned))) {
        status = 409;
        resp = { error: curStatus === "claimed" ? "claimed_by_another_session" : "not_claimed" };
        return;
      }
      msg.set("action_status", act === "done" ? "done" : "cancelled");
      if (orphaned) {
        msg.set("claimed_by_session", resolved.sess.id);
        msg.set("claimed_by_label", h.computeSenderLabel(node, resolved.proj));
      }
      txApp.save(msg);
    }
    resp = { ok: true, message: h.serializeMessage(msg) };
  });

  if (status === 200 && act !== "view") {
    h.util.writeAudit($app, "chat.action", h.util.actorLabel(e), msgID, `action=${act}`);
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

    const resByNode = {};
    try {
      const resRecs = txApp.findRecordsByFilter(
        "node_resources",
        "workspace = {:ws} && share_with_peers = true",
        "",
        500,
        0,
        { ws: wsID }
      ) || [];
      for (let i = 0; i < resRecs.length; i++) {
        const r = resRecs[i];
        const parseF = (name, fb) => {
          try {
            const raw = r.getString(name);
            return raw ? JSON.parse(raw) : fb;
          } catch (_) {
            return fb;
          }
        };
        resByNode[r.getString("node")] = {
          hardware: parseF("hardware", null),
          local_models: parseF("local_models", []),
          cloud_tools: parseF("cloud_tools", []),
          session_items: parseF("session_items", []),
          reported_at: r.getString("reported_at"),
        };
      }
    } catch (_) {
      // ignore if node_resources not migrated yet
    }

    const peers = [];
    for (let i = 0; i < activeSessions.length; i++) {
      const s = activeSessions[i];
      const p = projByID[s.getString("project")];
      const n = nodeByID[s.getString("node")];
      if (!p || !n) continue;
      const peerObj = {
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
      };
      if (resByNode[n.id]) {
        peerObj.resources = resByNode[n.id];
      }
      peers.push(peerObj);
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
    let members = [];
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
      members = h.listRoomMembers(txApp, activeRoomID);
    }

    const stdProjs = txApp.findRecordsByFilter(
      "projects",
      'archived = false && sensitivity = "standard"',
      "title",
      500,
      0
    ) || [];
    const standardProjects = [];
    for (let i = 0; i < stdProjs.length; i++) {
      const sp = stdProjs[i];
      standardProjects.push({
        id: sp.id,
        workspace_id: sp.getString("workspace"),
        title: sp.getString("title"),
        key: sp.getString("key"),
      });
    }

    resp = {
      rooms: roomList,
      active_room_id: activeRoomID,
      messages: messages,
      members: members,
      standard_projects: standardProjects,
      total_pending: pendingMsgs.length,
    };
  });

  return e.json(200, resp);
});

routerAdd("POST", "/api/cote/chat/room/create", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const wsID = String(body.workspace_id || "").trim();
  const kind = String(body.kind || "group").trim();
  const policy = String(body.policy || "moderated").trim();
  const rawMembers = Array.isArray(body.members) ? body.members : [];
  let turnBudget = parseInt(String(body.turn_budget || "15"), 10);
  if (isNaN(turnBudget) || turnBudget < 1 || turnBudget > 100) turnBudget = 15;

  if (!wsID || (kind !== "dm" && kind !== "group")) {
    return e.json(400, { error: "invalid_room_kind_or_workspace" });
  }
  if (!["moderated", "open", "paused"].includes(policy)) {
    return e.json(400, { error: "invalid_policy" });
  }
  if (kind === "dm" && rawMembers.length !== 2) {
    return e.json(400, { error: "dm_requires_two_members" });
  }
  if (kind === "group" && rawMembers.length < 2) {
    return e.json(400, { error: "group_requires_at_least_two_members" });
  }

  const allowedHarnesses = ["any", "claude-code", "codex", "antigravity", "opencode", "cowork"];
  let status = 200;
  let resp = {};
  let roomID = "";
  let roomNameOut = "";

  $app.runInTransaction((txApp) => {
    try {
      txApp.findRecordById("workspaces", wsID);
    } catch (_) {
      status = 404;
      resp = { error: "workspace_not_found" };
      return;
    }

    const validatedMembers = [];
    const nameParts = [];
    for (let i = 0; i < rawMembers.length; i++) {
      const rm = rawMembers[i] || {};
      const pid = String(rm.project_id || "").trim();
      const harness = String(rm.harness || "any").trim();
      const sessID = String(rm.session_id || "").trim();
      if (!pid || !allowedHarnesses.includes(harness)) {
        status = 400;
        resp = { error: "invalid_member" };
        return;
      }
      let proj;
      try {
        proj = txApp.findRecordById("projects", pid);
      } catch (_) {
        status = 404;
        resp = { error: "project_not_found" };
        return;
      }
      if (proj.getString("workspace") !== wsID) {
        status = 400;
        resp = { error: "cross_workspace_member_forbidden" };
        return;
      }
      if (proj.getString("sensitivity") !== "standard") {
        status = 403;
        resp = { error: "project_isolated" };
        return;
      }
      if (sessID) {
        let sessRec = null;
        try {
          sessRec = txApp.findRecordById("sessions", sessID);
        } catch (_) {}
        if (!sessRec || sessRec.getString("project") !== pid) {
          status = 400;
          resp = { error: "session_project_mismatch" };
          return;
        }
      }
      validatedMembers.push({ project_id: pid, harness: harness, session_id: sessID });
      nameParts.push(proj.getString("title") || pid);
    }

    let name = String(body.name || "").trim().replace(/^#/, "");
    if (!name) {
      name = `dm-${nameParts.join("-").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "").slice(0, 50)}-${Date.now().toString(36).slice(-4)}`;
    }
    name = h.util.sliceUTF8(name, 80);

    const roomCol = txApp.findCollectionByNameOrId("rooms");
    const roomRec = new Record(roomCol);
    roomRec.set("workspace", wsID);
    roomRec.set("kind", kind);
    roomRec.set("name", name);
    roomRec.set("policy", policy);
    roomRec.set("last_seq", 0);
    roomRec.set("turn_budget", turnBudget);
    roomRec.set("turns_used", 0);
    roomRec.set("archived", false);
    txApp.save(roomRec);

    const memCol = txApp.findCollectionByNameOrId("room_members");
    for (let i = 0; i < validatedMembers.length; i++) {
      const vm = validatedMembers[i];
      const mRec = new Record(memCol);
      mRec.set("room", roomRec.id);
      mRec.set("project", vm.project_id);
      mRec.set("harness", vm.harness);
      mRec.set("member_kind", vm.session_id ? "session" : "project");
      if (vm.session_id) mRec.set("session", vm.session_id);
      txApp.save(mRec);
    }

    roomID = roomRec.id;
    roomNameOut = name;
    resp = {
      ok: true,
      room: {
        id: roomRec.id,
        workspace_id: wsID,
        kind: kind,
        name: name,
        policy: policy,
        turn_budget: turnBudget,
        turns_used: 0,
        last_seq: 0,
      },
      members: h.listRoomMembers(txApp, roomRec.id),
    };
  });

  if (status === 200 && roomID) {
    h.util.writeAudit($app, "chat.room_create", h.util.actorLabel(e), roomID, `kind=${kind} name=${roomNameOut}`);
  }
  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/chat/room/members", (e) => {
  const h = require(`${__hooks}/lib/collab.js`);
  h.util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const roomID = String(body.room_id || "").trim();
  const toAdd = Array.isArray(body.add) ? body.add : [];
  const toRemove = Array.isArray(body.remove) ? body.remove : [];
  const allowedHarnesses = ["any", "claude-code", "codex", "antigravity", "opencode", "cowork"];

  if (!roomID) return e.json(400, { error: "room_id_required" });

  let status = 200;
  let resp = {};

  $app.runInTransaction((txApp) => {
    let room;
    try {
      room = txApp.findRecordById("rooms", roomID);
    } catch (_) {
      status = 404;
      resp = { error: "room_not_found" };
      return;
    }
    if (room.getString("kind") === "general") {
      status = 400;
      resp = { error: "general_membership_is_implicit" };
      return;
    }
    const wsID = room.getString("workspace");

    // Validate every add before any write: an early return commits the transaction.
    const adds = [];
    for (let i = 0; i < toAdd.length; i++) {
      const rm = toAdd[i] || {};
      const pid = String(rm.project_id || "").trim();
      const harness = String(rm.harness || "any").trim();
      const sessID = String(rm.session_id || "").trim();
      if (!pid || !allowedHarnesses.includes(harness)) {
        status = 400;
        resp = { error: "invalid_member" };
        return;
      }
      let proj;
      try {
        proj = txApp.findRecordById("projects", pid);
      } catch (_) {
        status = 404;
        resp = { error: "project_not_found" };
        return;
      }
      if (proj.getString("workspace") !== wsID) {
        status = 400;
        resp = { error: "cross_workspace_member_forbidden" };
        return;
      }
      if (proj.getString("sensitivity") !== "standard") {
        status = 403;
        resp = { error: "project_isolated" };
        return;
      }
      if (sessID) {
        let sessRec = null;
        try {
          sessRec = txApp.findRecordById("sessions", sessID);
        } catch (_) {}
        if (!sessRec || sessRec.getString("project") !== pid) {
          status = 400;
          resp = { error: "session_project_mismatch" };
          return;
        }
      }
      adds.push({ pid, harness, sessID });
    }

    for (let i = 0; i < toRemove.length; i++) {
      const mid = String(toRemove[i] || "").trim();
      if (!mid) continue;
      try {
        const mr = txApp.findRecordById("room_members", mid);
        if (mr && mr.getString("room") === roomID) txApp.delete(mr);
      } catch (_) {
        // ignore missing
      }
    }

    const memCol = txApp.findCollectionByNameOrId("room_members");
    for (const a of adds) {
      const mRec = new Record(memCol);
      mRec.set("room", roomID);
      mRec.set("project", a.pid);
      mRec.set("harness", a.harness);
      mRec.set("member_kind", a.sessID ? "session" : "project");
      if (a.sessID) mRec.set("session", a.sessID);
      txApp.save(mRec);
    }

    resp = { ok: true, members: h.listRoomMembers(txApp, roomID) };
  });

  return e.json(status, resp);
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
      const kind = msg.getString("kind");
      if (kind === "handoff" || kind === "review" || kind === "action") {
        const hubKeys = txApp.findRecordsByFilter("signing_keys", "id != ''", "-rotated_at", 1, 0) || [];
        const signed = body.sig_version === "cote-room-sig-v1" && body.signature && body.seq !== undefined && body.seq !== null && body.seq !== "";
        if (hubKeys.length > 0 && !signed) {
          status = 400;
          resp = { error: "signature_required" };
          return;
        }
      }
      const nextSeq = room.getInt("last_seq") + 1;
      const ownerCard = msg.getString("sender_type") === "owner";
      if (body.sig_version === "cote-room-sig-v1" && body.signature && parseInt(String(body.seq), 10) !== nextSeq) {
        status = 409;
        resp = { error: "seq_changed", expected_seq: nextSeq };
        return;
      }
      // An owner's own card (held only for signing) doesn't use an agent turn.
      const nextTurns = room.getInt("turns_used") + (ownerCard ? 0 : 1);
      const budget = room.getInt("turn_budget") || 15;
      room.set("last_seq", nextSeq);
      room.set("turns_used", nextTurns);
      if (!ownerCard && nextTurns >= budget) {
        room.set("policy", "paused");
        autoPaused = true;
      }
      txApp.save(room);

      msg.set("seq", nextSeq);
      msg.set("status", "published");
      if (body.sig_version === "cote-room-sig-v1" && body.signature) {
        msg.set("sig_version", "cote-room-sig-v1");
        msg.set("sig_key_id", String(body.sig_key_id || "").slice(0, 32));
        msg.set("sig_nonce", String(body.sig_nonce || "").slice(0, 64));
        msg.set("sig_at", parseInt(String(body.sig_at || "0"), 10) || 0);
        msg.set("sig_expires", parseInt(String(body.sig_expires || "0"), 10) || 0);
        msg.set("signature", String(body.signature || "").slice(0, 128));
      }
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
  if (!["note", "ask", "answer", "handoff", "review", "action"].includes(kind)) {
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

    const mentionRes = h.validateMentions(txApp, room.id, body.mentions);
    if (!mentionRes.ok) {
      status = 400;
      resp = { error: mentionRes.error };
      return;
    }

    // With signing on, an owner's own action card also waits for a signed approval,
    // so machines that require signatures can verify it like any other card.
    const isCard = ["handoff", "review", "action"].includes(kind);
    const needsSignedApproval =
      isCard && (txApp.findRecordsByFilter("signing_keys", "id != ''", "", 1, 0) || []).length > 0;
    const nextSeq = needsSignedApproval ? 0 : room.getInt("last_seq") + 1;
    if (!needsSignedApproval) room.set("last_seq", nextSeq);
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
    if (mentionRes.ids.length > 0) {
      msg.set("mentions", mentionRes.ids);
    }
    msg.set("kind", kind);
    if (["handoff", "review", "action"].includes(kind)) {
      msg.set("action_status", "open");
    }
    msg.set("body", clippedBody);
    msg.set("status", needsSignedApproval ? "pending" : "published");
    msg.set("at", new DateTime());
    txApp.save(msg);

    msgID = msg.id;
    resp = {
      ok: true,
      message: h.serializeMessage(msg),
      needs_approval: needsSignedApproval,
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
      try {
        const projClaims = txApp.findRecordsByFilter("claims", "project = {:p}", "", 500, 0, { p: projectID }) || [];
        for (let i = 0; i < projClaims.length; i++) {
          txApp.delete(projClaims[i]);
        }
      } catch (_) {
        // ignore if claims does not exist yet
      }
      if (redactHistory) {
        // Page until every message from this project is redacted.
        for (;;) {
          const msgs = txApp.findRecordsByFilter("room_messages", 'sender_project = {:p} && (body != "[redacted]" || sender_label != "[redacted project]")', "", 500, 0, { p: projectID }) || [];
          if (msgs.length === 0) break;
          for (let i = 0; i < msgs.length; i++) {
            msgs[i].set("body", "[redacted]");
            msgs[i].set("sender_label", "[redacted project]");
            txApp.save(msgs[i]);
            redactedMessages++;
          }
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
