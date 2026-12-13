/// <reference path="../pb_data/types.d.ts" />

cronAdd("stale", "*/5 * * * *", () => {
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

  $app.runInTransaction((txApp) => {
    const working = txApp.findRecordsByFilter(
      "sessions",
      'state = "working" && (last_event_at <= {:cutoff} || last_event_at = "")',
      "",
      500,
      0,
      { cutoff: cutoffStr }
    );
    for (let i = 0; i < working.length; i++) {
      working[i].set("state", "stale");
      txApp.save(working[i]);
    }

    const expired = txApp.findRecordsByFilter(
      "enrollments",
      'expires < {:now} && status != "collected"',
      "",
      500,
      0,
      { now: nowStr }
    );
    for (let i = 0; i < expired.length; i++) {
      const rec = expired[i];
      if (rec.getString("credentials")) {
        rec.set("credentials", null);
        txApp.save(rec);
      }
    }

    const expiredMsgs = txApp.findRecordsByFilter(
      "messages",
      'status = "queued" && expires != "" && expires < {:now}',
      "",
      500,
      0,
      { now: nowStr }
    );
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
    );
    for (let i = 0; i < ambiguousMsgs.length; i++) {
      ambiguousMsgs[i].set("status", "ambiguous");
      txApp.save(ambiguousMsgs[i]);
    }
  });
});

if ($os.getenv("COTE_TEST") === "1" || $os.getenv("HUB_TEST") === "1") {
  routerAdd("POST", "/api/cote/test/run-cron", (e) => {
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

    $app.runInTransaction((txApp) => {
      const working = txApp.findRecordsByFilter(
        "sessions",
        'state = "working" && (last_event_at <= {:cutoff} || last_event_at = "")',
        "",
        500,
        0,
        { cutoff: cutoffStr }
      );
      for (let i = 0; i < working.length; i++) {
        working[i].set("state", "stale");
        txApp.save(working[i]);
        staled++;
      }

      const expired = txApp.findRecordsByFilter(
        "enrollments",
        'expires < {:now} && status != "collected"',
        "",
        500,
        0,
        { now: nowStr }
      );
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
      );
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
      );
      for (let i = 0; i < ambiguousMsgs.length; i++) {
        ambiguousMsgs[i].set("status", "ambiguous");
        txApp.save(ambiguousMsgs[i]);
      }
    });

    return e.json(200, {
      ok: true,
      staled: staled,
      cleaned_enrollments: cleaned,
    });
  });
}
