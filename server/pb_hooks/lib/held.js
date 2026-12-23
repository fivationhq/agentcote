/// <reference path="../../pb_data/types.d.ts" />

// A machine that couldn't reach the hub sends its event later, with the time it has
// waited (held_ms). That is a duration, so the machine's clock doesn't matter.
const MAX_MS = 7 * 24 * 3600 * 1000;
// A request takes less than this, so the first attempt was stored within it.
const SLACK_MS = 5 * 1000;

// payload is as the hub stores it: of a long one, only the start.
// Whether the hub already has this event (only its reply was lost) or a newer one of the session.
function superseded(app, sess, evType, payload, heldMs) {
  const happened = Date.now() - Math.min(heldMs, MAX_MS);
  // The newest event that says something about the state; a plain heartbeat doesn't.
  const newest = app.findRecordsByFilter(
    "events",
    'session = {:sid} && at >= {:from} && (type != "heartbeat" || payload.question_done = true || payload.permission_done = true)',
    "-at,-@rowid",
    1,
    0,
    { sid: sess.id, from: new DateTime(new Date(happened - SLACK_MS).toISOString()).string() }
  )[0];
  if (!newest) {
    return false;
  }
  if (newest.getDateTime("at").time().unixMilli() > happened + SLACK_MS) {
    return true;
  }
  const what = (type, p) => JSON.stringify([type, String(p.text || p.preview || ""), p.question_done === true, p.permission_done === true]);
  return what(newest.getString("type"), JSON.parse(newest.getString("payload") || "null") || {}) === what(evType, payload);
}

module.exports = { superseded };
