function runStaleAndMaintenance(app, util) {
  const rawMin = $os.getenv("COTE_STALE_MIN") || $os.getenv("HUB_STALE_MIN");
  let staleMin = 60;
  if (rawMin !== undefined && rawMin !== null && String(rawMin).trim() !== "") {
    const parsed = parseInt(String(rawMin), 10);
    if (!isNaN(parsed) && parsed >= 0) {
      staleMin = parsed;
    }
  }

  const nowMs = Date.now();
  const cutoffStr = new DateTime(new Date(nowMs - staleMin * 60 * 1000).toISOString()).string();
  const nowStr = new DateTime(new Date(nowMs).toISOString()).string();

  let staled = 0;
  let cleaned = 0;
  let archived = 0;
  const staleAlerts = [];

  app.runInTransaction((txApp) => {
    const working = txApp.findRecordsByFilter(
      "sessions",
      'state = "working" && (last_event_at <= {:cutoff} || last_event_at = "")',
      "",
      500,
      0,
      { cutoff: cutoffStr }
    ) || [];
    for (let i = 0; i < working.length; i++) {
      const s = working[i];
      s.set("state", "stale");
      txApp.save(s);
      staled++;

      try {
        const proj = txApp.findRecordById("projects", s.getString("project"));
        const wsID = proj ? proj.getString("workspace") : "";
        let wsName = "";
        if (wsID) {
          try {
            const ws = txApp.findRecordById("workspaces", wsID);
            if (ws) wsName = ws.getString("name");
          } catch (_) {
            // ignore
          }
        }
        let machine = "";
        try {
          const n = txApp.findRecordById("nodes", s.getString("node"));
          if (n) machine = n.getString("machine");
        } catch (_) {
          // ignore
        }
        staleAlerts.push({
          workspace_id: wsID,
          workspace_name: wsName,
          project_id: proj ? proj.id : s.getString("project"),
          project_key: proj ? proj.getString("key") : "",
          project_title: proj ? proj.getString("title") : "",
          session_id: s.id,
          node_id: s.getString("node"),
          machine: machine,
          summary: "Session became stale",
        });
        try {
          const staleClaims = txApp.findRecordsByFilter("claims", "session = {:sid}", "", 100, 0, { sid: s.id }) || [];
          for (let k = 0; k < staleClaims.length; k++) {
            txApp.delete(staleClaims[k]);
          }
        } catch (_) {
          // ignore if claims collection does not exist yet
        }
      } catch (_) {
        // ignore alert metadata lookup errors
      }
    }

    archived = require(`${__hooks}/lib/resource_hub.js`).archiveStale(txApp, nowMs);

    const expired = txApp.findRecordsByFilter(
      "enrollments",
      'expires < {:now} && status != "collected"',
      "",
      500,
      0,
      { now: nowStr }
    ) || [];
    for (let i = 0; i < expired.length; i++) {
      const rec = expired[i];
      if (rec.getString("credentials")) {
        rec.set("credentials", null);
        txApp.save(rec);
        cleaned++;
      }
    }

    const expiredMsgs = txApp.findRecordsByFilter(
      "messages",
      'status = "queued" && expires != "" && expires < {:now}',
      "",
      500,
      0,
      { now: nowStr }
    ) || [];
    for (let i = 0; i < expiredMsgs.length; i++) {
      expiredMsgs[i].set("status", "expired");
      txApp.save(expiredMsgs[i]);
    }

    const ambiguousMsgs = txApp.findRecordsByFilter(
      "messages",
      'status = "leased" && lease_until != "" && lease_until < {:now}',
      "",
      500,
      0,
      { now: nowStr }
    ) || [];
    for (let i = 0; i < ambiguousMsgs.length; i++) {
      ambiguousMsgs[i].set("status", "ambiguous");
      txApp.save(ambiguousMsgs[i]);
    }

    try {
      const expiredClaims = txApp.findRecordsByFilter(
        "claims",
        'expires_at != "" && expires_at <= {:now}',
        "",
        500,
        0,
        { now: nowStr }
      ) || [];
      for (let i = 0; i < expiredClaims.length; i++) {
        txApp.delete(expiredClaims[i]);
      }
    } catch (_) {
      // ignore if claims collection does not exist yet
    }
  });

  // In its own transaction: a failure here must not undo or block the maintenance above.
  try {
    app.runInTransaction((txApp) => require(`${__hooks}/lib/resource_hub.js`).removeOrphans(txApp));
  } catch (err) {
    console.error("resource cleanup failed: " + err);
  }

  // Dispatch stale webhooks outside the DB transaction so HTTP I/O never blocks SQLite.
  for (let i = 0; i < staleAlerts.length; i++) {
    const a = staleAlerts[i];
    util.dispatchWebhooks(app, "stale", a.workspace_id, a);
  }

  return { staled: staled, cleaned: cleaned, archived: archived };
}

function runRetention(app) {
  const rawDays = $os.getenv("COTE_RETENTION_DAYS");
  let days = 90;
  if (rawDays !== undefined && rawDays !== null && String(rawDays).trim() !== "") {
    const parsed = parseInt(String(rawDays).trim(), 10);
    if (!isNaN(parsed) && parsed >= 0) {
      days = parsed;
    }
  }
  if (days <= 0) {
    return { events: 0, messages: 0, audit_logs: 0, room_messages: 0 };
  }

  const cutoffStr = new DateTime(new Date(Date.now() - days * 24 * 3600 * 1000).toISOString()).string();
  const pruned = { events: 0, messages: 0, audit_logs: 0, room_messages: 0 };

  app.runInTransaction((txApp) => {
    const pruneCol = (colName, filter, key) => {
      while (true) {
        const recs = txApp.findRecordsByFilter(colName, filter, "", 500, 0, { cutoff: cutoffStr }) || [];
        if (recs.length === 0) break;
        for (let i = 0; i < recs.length; i++) {
          txApp.delete(recs[i]);
          pruned[key]++;
        }
      }
    };

    pruneCol("events", 'at != "" && at < {:cutoff}', "events");
    pruneCol(
      "messages",
      '(status = "acked" || status = "expired" || status = "cancelled" || status = "ambiguous") && expires != "" && expires < {:cutoff}',
      "messages"
    );
    pruneCol("audit_logs", 'at != "" && at < {:cutoff}', "audit_logs");
    try {
      pruneCol("room_messages", 'at != "" && at < {:cutoff}', "room_messages");
    } catch (_) {
      // ignore if room_messages collection does not exist yet
    }
  });

  return pruned;
}

module.exports = {
  runStaleAndMaintenance,
  runRetention,
};
