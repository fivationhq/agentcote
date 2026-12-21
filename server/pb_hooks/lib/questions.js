/// <reference path="../../pb_data/types.d.ts" />

// The newest open question or permission prompt of a session, or null.
// Requests have no created field, so insertion order (@rowid) decides.
function newestOpen(app, sessionID) {
  const found = app.findRecordsByFilter("requests", 'session = {:sid} && status = "open"', "-@rowid", 1, 0, { sid: sessionID });
  return found && found.length > 0 ? found[0] : null;
}

// "" when the session is still what the owner was looking at, else "session_changed".
// Call it inside the transaction that queues the message.
function checkExpected(app, sess, kind, expect) {
  const changed = "session_changed";
  if (String(expect.project_id || "") !== sess.getString("project")) return changed;
  if (kind === "stop") return "";
  const open = newestOpen(app, sess.id);
  if (kind === "instruct") return open || expect.request_id ? changed : "";
  if (!open || open.getString("kind") !== "question") return changed;
  return open.id === String(expect.request_id || "") ? "" : changed;
}

// The start of the question a message answers, or "".
function questionText(app, message) {
  const id = message.getString("request");
  if (!id) return "";
  try {
    return app.findRecordById("requests", id).getString("summary").slice(0, 300);
  } catch (_) {
    return "";
  }
}

// The harness says this question was answered or skipped in its own terminal.
// Closes only that question, then moves the session on if nothing else is open.
function closeAnswered(app, sess, text) {
  // Compared here: a filter can't express every character.
  const open = app.findRecordsByFilter("requests", 'session = {:sid} && status = "open" && kind = "question"', "", 100, 0, { sid: sess.id });
  for (let i = 0; i < open.length; i++) {
    if (open[i].getString("summary") !== text) continue;
    open[i].set("status", "closed");
    app.save(open[i]);
  }
  resume(app, sess);
}

// The harness says no agent of this session waits for a permission any more.
function closePermissions(app, sess) {
  const open = app.findRecordsByFilter("requests", 'session = {:sid} && status = "open" && kind = "permission"', "", 100, 0, { sid: sess.id });
  for (let i = 0; i < open.length; i++) {
    open[i].set("status", "closed");
    app.save(open[i]);
  }
  resume(app, sess);
}

// The session works again once nothing is open.
function resume(app, sess) {
  // Also when the owner's answer had closed the question: only now has the session moved on.
  if (sess.getString("state") === "needs_you" && !newestOpen(app, sess.id)) {
    sess.set("state", "working");
    app.save(sess);
  }
}

// `cote console` asks for the list every few seconds. While it does, sessions may wait for its answer.
const CONSOLE_KEY = "cote_console_seen";
const CONSOLE_TTL_MS = 20 * 1000;

function markConsole(app) {
  app.store().set(CONSOLE_KEY, Date.now());
}

function consoleOpen(app) {
  return Date.now() - Number(app.store().get(CONSOLE_KEY) || 0) < CONSOLE_TTL_MS;
}

// A session that waits for the answer to one question checks every 2 seconds.
// Until 10 seconds after its last check, nothing else is given that answer.
// ponytail: one small number per waited-for question stays in memory until the hub restarts.
const WAIT_TTL_MS = 10 * 1000;

function markWaiting(app, requestID) {
  app.store().set("cote_wait_" + requestID, Date.now());
}

function isWaitedFor(app, id) {
  return id !== "" && Date.now() - Number(app.store().get("cote_wait_" + id) || 0) < WAIT_TTL_MS;
}

module.exports = {
  newestOpen,
  checkExpected,
  questionText,
  closeAnswered,
  closePermissions,
  markConsole,
  consoleOpen,
  markWaiting,
  isWaitedFor,
};
