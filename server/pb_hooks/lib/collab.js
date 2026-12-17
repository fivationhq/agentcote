// Shared collaboration helpers loaded inside PocketBase JSVM routerAdd handlers.
const util = require(`${__hooks}/lib/util.js`);

function ensureGeneralRoom(txApp, wsID) {
  const existing = txApp.findRecordsByFilter(
    "rooms",
    'workspace = {:ws} && kind = "general"',
    "",
    1,
    0,
    { ws: wsID }
  );
  if (existing && existing.length > 0) {
    return existing[0];
  }
  const col = txApp.findCollectionByNameOrId("rooms");
  const rec = new Record(col);
  rec.set("workspace", wsID);
  rec.set("kind", "general");
  rec.set("name", "general");
  rec.set("policy", "moderated");
  rec.set("last_seq", 0);
  rec.set("turn_budget", 15);
  rec.set("turns_used", 0);
  rec.set("archived", false);
  txApp.save(rec);
  return rec;
}

function resolveLiveStandardSession(txApp, node, harnessSessionID, projectKey) {
  const wsID = node.getString("workspace");
  const key = String(projectKey || "").trim();
  const sid = String(harnessSessionID || "").trim();

  if (!key) {
    return { status: 400, error: "project_key_required" };
  }

  const projs = txApp.findRecordsByFilter(
    "projects",
    "workspace = {:ws} && key = {:key}",
    "",
    1,
    0,
    { ws: wsID, key: key }
  );
  if (!projs || projs.length === 0) {
    return { status: 404, error: "project_not_found" };
  }
  const proj = projs[0];
  if (proj.getBool("archived")) {
    return { status: 403, error: "project_archived" };
  }
  if (proj.getString("sensitivity") !== "standard") {
    return { status: 403, error: "project_isolated" };
  }

  let sessions = [];
  if (sid) {
    sessions = txApp.findRecordsByFilter(
      "sessions",
      'node = {:node} && project = {:proj} && harness_session_id = {:sid} && state != "ended"',
      "-last_event_at",
      1,
      0,
      { node: node.id, proj: proj.id, sid: sid }
    );
  } else {
    sessions = txApp.findRecordsByFilter(
      "sessions",
      'node = {:node} && project = {:proj} && state != "ended"',
      "-last_event_at",
      1,
      0,
      { node: node.id, proj: proj.id }
    );
  }
  if (!sessions || sessions.length === 0) {
    return { status: 404, error: "session_not_found" };
  }
  return { status: 200, proj: proj, sess: sessions[0] };
}

function findRoomForWorkspace(txApp, wsID, roomRef) {
  const ref = String(roomRef || "").trim();
  if (!ref) return null;
  try {
    const byID = txApp.findRecordById("rooms", ref);
    if (byID && byID.getString("workspace") === wsID) {
      return byID;
    }
  } catch (_) {
    // try by name
  }
  const cleanName = ref.replace(/^#/, "");
  const byName = txApp.findRecordsByFilter(
    "rooms",
    "workspace = {:ws} && name = {:name}",
    "",
    1,
    0,
    { ws: wsID, name: cleanName }
  );
  if (byName && byName.length > 0) {
    return byName[0];
  }
  return null;
}

function canAccessRoom(txApp, room, node, proj, sess) {
  if (!room || room.getBool("archived")) return false;
  if (room.getString("workspace") !== node.getString("workspace")) return false;
  if (proj.getString("sensitivity") !== "standard") return false;
  if (room.getString("kind") === "general") {
    return true;
  }
  const members = txApp.findRecordsByFilter(
    "room_members",
    'room = {:room} && project = {:proj} && (member_kind = "project" || session = {:sess})',
    "",
    0,
    0,
    { room: room.id, proj: proj.id, sess: sess.id }
  ) || [];
  const nodeHarness = node.getString("harness");
  for (let i = 0; i < members.length; i++) {
    const m = members[i];
    const mh = m.getString("harness");
    const ms = m.getString("session");
    if (mh !== "any" && mh !== nodeHarness) continue;
    // A session member needs an exact session match; an empty session grants nothing.
    if (m.getString("member_kind") === "session") {
      if (ms !== "" && ms === sess.id) return true;
    } else if (m.getString("member_kind") === "project" && ms === "") {
      // Fail closed: only an explicit, session-free project member grants project-wide access.
      return true;
    }
  }
  return false;
}

function computeSenderLabel(node, proj) {
  const harness = node.getString("harness") || "agent";
  const machine = node.getString("label") || node.getString("machine") || "node";
  const title = proj.getString("title") || proj.getString("key") || "project";
  const raw = `${harness}@${machine} · ${title}`;
  return util.sliceUTF8(raw, 120);
}

function parseEnvLimit(name, fallback) {
  const raw = $os.getenv(name);
  if (raw !== undefined && raw !== null && String(raw).trim() !== "") {
    const n = parseInt(String(raw).trim(), 10);
    if (!isNaN(n) && n > 0) return n;
  }
  return fallback;
}

function checkChatRateLimit(app, nodeID, roomID) {
  const nodeLimit = parseEnvLimit("COTE_CHAT_NODE_LIMIT_PER_MIN", 10);
  const roomLimit = parseEnvLimit("COTE_CHAT_ROOM_LIMIT_PER_MIN", 30);
  const nowMs = Date.now();
  const windowMs = 60 * 1000;
  const store = app.store();

  const checkBucket = (key, limit) => {
    const raw = store.get(key);
    let arr = [];
    if (Array.isArray(raw)) {
      arr = raw;
    } else if (typeof raw === "string" && raw) {
      try {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) arr = parsed;
      } catch (_) {
        arr = [];
      }
    }
    const kept = [];
    for (let i = 0; i < arr.length; i++) {
      if (nowMs - arr[i] < windowMs) kept.push(arr[i]);
    }
    if (kept.length >= limit) {
      const oldest = kept[0] || nowMs;
      const retrySec = Math.max(1, Math.ceil((windowMs - (nowMs - oldest)) / 1000));
      return { ok: false, retryAfter: retrySec, kept: kept };
    }
    kept.push(nowMs);
    return { ok: true, retryAfter: 0, kept: kept };
  };

  const nodeKey = `cote_chat_rl_node_${nodeID}`;
  const roomKey = `cote_chat_rl_room_${roomID}`;

  const nr = checkBucket(nodeKey, nodeLimit);
  if (!nr.ok) {
    return { ok: false, retryAfter: nr.retryAfter };
  }
  const rr = checkBucket(roomKey, roomLimit);
  if (!rr.ok) {
    return { ok: false, retryAfter: rr.retryAfter };
  }
  store.set(nodeKey, JSON.stringify(nr.kept));
  store.set(roomKey, JSON.stringify(rr.kept));
  return { ok: true, retryAfter: 0 };
}

function parseJSONArray(raw) {
  if (!raw) return [];
  if (Array.isArray(raw)) return raw;
  try {
    const parsed = JSON.parse(String(raw));
    return Array.isArray(parsed) ? parsed : [];
  } catch (_) {
    return [];
  }
}

function serializeMessage(m) {
  const out = {
    id: m.id,
    room: m.getString("room"),
    seq: m.getInt("seq"),
    sender_type: m.getString("sender_type"),
    sender_session: m.getString("sender_session"),
    sender_project: m.getString("sender_project"),
    sender_label: m.getString("sender_label"),
    mentions: parseJSONArray(m.getString("mentions")),
    kind: m.getString("kind"),
    body: m.getString("body"),
    status: m.getString("status"),
    at: m.getString("at"),
  };
  const actStatus = m.getString("action_status");
  if (actStatus) out.action_status = actStatus;
  const claimedSess = m.getString("claimed_by_session");
  if (claimedSess) out.claimed_by_session = claimedSess;
  const claimedLabel = m.getString("claimed_by_label");
  if (claimedLabel) out.claimed_by_label = claimedLabel;
  const sigVer = m.getString("sig_version");
  if (sigVer) {
    out.sig_version = sigVer;
    out.sig_key_id = m.getString("sig_key_id");
    out.sig_nonce = m.getString("sig_nonce");
    out.sig_at = m.getInt("sig_at");
    out.sig_expires = m.getInt("sig_expires");
    out.signature = m.getString("signature");
  }
  return out;
}

function listRoomMembers(txApp, roomID) {
  const members = txApp.findRecordsByFilter("room_members", "room = {:room}", "id", 100, 0, { room: roomID }) || [];
  const out = [];
  for (let i = 0; i < members.length; i++) {
    const m = members[i];
    const pid = m.getString("project");
    let projTitle = pid;
    try {
      const p = txApp.findRecordById("projects", pid);
      if (p) projTitle = p.getString("title") || p.getString("key") || pid;
    } catch (_) {
      // keep pid
    }
    const harness = m.getString("harness") || "any";
    out.push({
      id: m.id,
      project_id: pid,
      project_title: projTitle,
      harness: harness,
      session_id: m.getString("session"),
      label: harness === "any" ? projTitle : `${projTitle} (${harness})`,
    });
  }
  return out;
}

function validateMentions(txApp, roomID, rawMentions) {
  if (rawMentions === undefined || rawMentions === null) {
    return { ok: true, ids: [] };
  }
  if (!Array.isArray(rawMentions)) {
    return { ok: false, error: "invalid_mention" };
  }
  if (rawMentions.length === 0) {
    return { ok: true, ids: [] };
  }
  const members = txApp.findRecordsByFilter("room_members", "room = {:room}", "", 100, 0, { room: roomID }) || [];
  const validSet = {};
  for (let i = 0; i < members.length; i++) {
    validSet[members[i].id] = true;
  }
  const seen = {};
  const ids = [];
  for (let i = 0; i < rawMentions.length && ids.length < 20; i++) {
    const mid = String(rawMentions[i] || "").trim();
    if (!mid || !validSet[mid]) {
      return { ok: false, error: "invalid_mention" };
    }
    if (!seen[mid]) {
      seen[mid] = true;
      ids.push(mid);
    }
  }
  return { ok: true, ids: ids };
}

function getCursorSeq(txApp, roomID, nodeID, projID) {
  const rows = txApp.findRecordsByFilter(
    "room_cursors",
    "room = {:room} && node = {:node} && project = {:proj}",
    "",
    1,
    0,
    { room: roomID, node: nodeID, proj: projID }
  );
  if (rows && rows.length > 0) {
    return { rec: rows[0], seq: rows[0].getInt("last_read_seq") };
  }
  return { rec: null, seq: 0 };
}

// Published messages after a cursor. With excludeOwn, posts by any session of this node in
// this project are left out: read cursors are kept per (room, node, project), so that is "own".
// Filtering and counting happen in SQL, before any limit, and never assume seq has no gaps
// (retention deletes old messages).
function messagesAfterExp(roomID, sinceSeq, nodeID, projID, excludeOwn) {
  let sql = "room = {:room} AND status = 'published' AND seq > {:since}";
  if (excludeOwn) {
    sql += " AND NOT (sender_project = {:proj} AND sender_session IN (SELECT id FROM sessions WHERE node = {:node}))";
  }
  return $dbx.exp(sql, { room: roomID, since: sinceSeq, proj: projID, node: nodeID });
}

module.exports = {
  messagesAfterExp,
  util,
  ensureGeneralRoom,
  resolveLiveStandardSession,
  findRoomForWorkspace,
  canAccessRoom,
  computeSenderLabel,
  checkChatRateLimit,
  serializeMessage,
  listRoomMembers,
  validateMentions,
  getCursorSeq,
};
