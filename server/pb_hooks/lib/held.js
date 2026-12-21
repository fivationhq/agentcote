/// <reference path="../../pb_data/types.d.ts" />

// A machine that couldn't reach the hub sends its event later, with the time it has
// waited (held_ms). That is a duration, so the machine's clock doesn't matter.
const MAX_MS = 7 * 24 * 3600 * 1000;
// A request takes less than this, so the first attempt was stored within it.
const SLACK_MS = 5 * 1000;

// Whether the hub already has this event (only its reply was lost) or a newer one of the session.
function superseded(app, sess, evType, payload, heldMs) {
  const happened = Date.now() - Math.min(heldMs, MAX_MS);
  const iso = (ms) => new DateTime(new Date(ms).toISOString()).string();
  // Plain heartbeats say nothing about the state.
  const kinds = '(type != "heartbeat" || payload.question_done = true || payload.permission_done = true)';
  const args = { sid: sess.id, from: iso(happened - SLACK_MS), to: iso(happened + SLACK_MS) };
  if (app.findRecordsByFilter("events", `session = {:sid} && at > {:to} && ${kinds}`, "", 1, 0, args).length > 0) {
    return true;
  }
  const same = app.findRecordsByFilter("events", "session = {:sid} && at >= {:from} && at <= {:to} && type = {:type}", "", 50, 0, {
    sid: args.sid,
    from: args.from,
    to: args.to,
    type: evType,
  });
  const text = String(payload.text || "");
  return same.some((ev) => String((JSON.parse(ev.getString("payload") || "null") || {}).text || "") === text);
}

module.exports = { superseded };
