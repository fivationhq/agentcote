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

module.exports = { newestOpen, checkExpected };
