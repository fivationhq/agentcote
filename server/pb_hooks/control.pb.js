/// <reference path="../pb_data/types.d.ts" />

routerAdd("POST", "/api/cote/message", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const sessionID = String(body.session_id || "").trim();
  const kind = String(body.kind || "").trim();
  let msgBody = String(body.body || "").trim();
  const choice = String(body.choice || "").trim().slice(0, 500);
  let requestID = String(body.request_id || "").trim();
  // Optional: the project and question the owner was looking at. If either has changed, nothing is queued.
  const expect = body.expect && typeof body.expect === "object" ? body.expect : null;

  if (!sessionID) {
    return e.json(400, { error: "session_id_required" });
  }
  if (expect) {
    const expected = String(expect.request_id || "").trim();
    if (requestID && requestID !== expected) {
      return e.json(400, { error: "request_id_conflict" });
    }
    requestID = expected;
  }
  const allowedKinds = ["instruct", "answer", "stop"];
  if (!allowedKinds.includes(kind)) {
    return e.json(400, { error: "invalid_kind" });
  }
  if (kind === "stop") {
    if (!msgBody) {
      msgBody = "Wrap up the current task and report final status.";
    }
  } else if (!msgBody && !choice) {
    return e.json(400, { error: "body_or_choice_required" });
  }
  msgBody = msgBody.slice(0, 4000);

  const sigVersion = String(body.sig_version || "").trim().slice(0, 16);
  const sigKeyID = String(body.sig_key_id || "").trim().slice(0, 32);
  const sigNonce = String(body.sig_nonce || "").trim().slice(0, 64);
  const sigAt = parseInt(String(body.sig_at || "0"), 10) || 0;
  const sigExpires = parseInt(String(body.sig_expires || "0"), 10) || 0;
  const signature = String(body.signature || "").trim().slice(0, 128);
  const isSigned =
    sigVersion === "v1" &&
    sigKeyID !== "" &&
    sigNonce !== "" &&
    signature !== "" &&
    sigAt > 0 &&
    sigExpires > 0;

  let status = 500;
  let resp = { error: "message_create_failed" };

  $app.runInTransaction((txApp) => {
    let sess;
    try {
      sess = txApp.findRecordById("sessions", sessionID);
    } catch (_) {
      status = 404;
      resp = { error: "session_not_found" };
      return;
    }

    if (sess.getString("state") === "ended") {
      status = 400;
      resp = { error: "session_ended" };
      return;
    }
    if (expect) {
      const questions = require(`${__hooks}/lib/questions.js`);
      const changed = questions.checkExpected(txApp, sess, kind, expect);
      if (changed) {
        status = 409;
        resp = { error: changed };
        return;
      }
    }

    const latest = txApp.findRecordsByFilter(
      "messages",
      "session = {:sid}",
      "-seq",
      1,
      0,
      { sid: sess.id }
    );
    const nextSeq = latest && latest.length > 0 ? latest[0].getInt("seq") + 1 : 1;

    const expires = new DateTime(new Date(Date.now() + 24 * 3600 * 1000).toISOString());

    const msgCol = txApp.findCollectionByNameOrId("messages");
    const rec = new Record(msgCol);
    rec.set("session", sess.id);
    rec.set("project", sess.getString("project"));
    rec.set("kind", kind);
    rec.set("body", msgBody);
    rec.set("choice", choice);
    rec.set("seq", nextSeq);
    rec.set("status", "queued");
    rec.set("origin", "web");
    rec.set("expires", expires);
    if (isSigned) {
      rec.set("sig_version", sigVersion);
      rec.set("sig_key_id", sigKeyID);
      rec.set("sig_nonce", sigNonce);
      rec.set("sig_at", sigAt);
      rec.set("sig_expires", sigExpires);
      rec.set("signature", signature);
    }

    if (kind === "answer") {
      if (requestID) {
        try {
          const reqRec = txApp.findRecordById("requests", requestID);
          if (reqRec.getString("session") === sess.id) {
            rec.set("request", reqRec.id);
            if (reqRec.getString("status") === "open") {
              reqRec.set("status", "closed");
              txApp.save(reqRec);
            }
          }
        } catch (_) {
          // ignore unknown request_id
        }
      } else {
        const openQuestions = txApp.findRecordsByFilter(
          "requests",
          'session = {:sid} && kind = "question" && status = "open"',
          "-@rowid",
          1,
          0,
          { sid: sess.id }
        );
        if (openQuestions.length > 0) {
          rec.set("request", openQuestions[0].id);
          openQuestions[0].set("status", "closed");
          txApp.save(openQuestions[0]);
        }
      }
    }

    txApp.save(rec);

    status = 200;
    resp = {
      message_id: rec.id,
      seq: nextSeq,
      status: "queued",
    };
    if (kind === "answer") {
      // false: the session asks at its own terminal, and reads this when its turn ends
      resp.waiting = require(`${__hooks}/lib/questions.js`).isWaitedFor($app, rec.getString("request"));
    }
  });

  if (status === 200) {
    util.writeAudit(
      $app,
      "message.send",
      util.actorLabel(e),
      sessionID,
      "kind=" + kind + " seq=" + resp.seq + " signed=" + (isSigned ? "true" : "false")
    );
  }

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/message/cancel", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const messageID = String(body.message_id || "").trim();
  if (!messageID) {
    return e.json(400, { error: "message_id_required" });
  }

  let status = 500;
  let resp = { error: "cancel_failed" };

  $app.runInTransaction((txApp) => {
    let rec;
    try {
      rec = txApp.findRecordById("messages", messageID);
    } catch (_) {
      status = 404;
      resp = { error: "message_not_found" };
      return;
    }

    const cur = rec.getString("status");
    if (cur !== "queued" && cur !== "ambiguous") {
      status = 409;
      resp = { error: "message_not_cancellable", status: cur };
      return;
    }

    rec.set("status", "cancelled");
    txApp.save(rec);

    status = 200;
    resp = { ok: true, status: "cancelled" };
  });

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/message/update", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const messageID = String(body.message_id || "").trim();
  if (!messageID) {
    return e.json(400, { error: "message_id_required" });
  }

  const hasChoice = body.choice !== undefined;
  let nextBody = String(body.body || "").trim().slice(0, 4000);
  const rawChoice = hasChoice ? String(body.choice || "").trim().slice(0, 500) : "";

  const sigVersion = String(body.sig_version || "").trim().slice(0, 16);
  const sigKeyID = String(body.sig_key_id || "").trim().slice(0, 32);
  const sigNonce = String(body.sig_nonce || "").trim().slice(0, 64);
  const sigAt = parseInt(String(body.sig_at || "0"), 10) || 0;
  const sigExpires = parseInt(String(body.sig_expires || "0"), 10) || 0;
  const signature = String(body.signature || "").trim().slice(0, 128);
  const isSigned =
    sigVersion === "v1" &&
    sigKeyID !== "" &&
    sigNonce !== "" &&
    signature !== "" &&
    sigAt > 0 &&
    sigExpires > 0;

  let status = 500;
  let resp = { error: "update_failed" };

  $app.runInTransaction((txApp) => {
    let rec;
    try {
      rec = txApp.findRecordById("messages", messageID);
    } catch (_) {
      status = 404;
      resp = { error: "message_not_found" };
      return;
    }

    const cur = rec.getString("status");
    if (cur !== "queued") {
      status = 409;
      resp = { error: "message_not_editable", status: cur };
      return;
    }

    const kind = rec.getString("kind");
    const nextChoice = hasChoice ? rawChoice : rec.getString("choice");
    if (kind === "stop") {
      if (!nextBody) {
        nextBody = "Wrap up the current task and report final status.";
      }
    } else if (!nextBody && !nextChoice) {
      status = 400;
      resp = { error: "body_or_choice_required" };
      return;
    }

    rec.set("body", nextBody);
    rec.set("choice", nextChoice);
    if (isSigned) {
      rec.set("sig_version", sigVersion);
      rec.set("sig_key_id", sigKeyID);
      rec.set("sig_nonce", sigNonce);
      rec.set("sig_at", sigAt);
      rec.set("sig_expires", sigExpires);
      rec.set("signature", signature);
    } else {
      rec.set("sig_version", "");
      rec.set("sig_key_id", "");
      rec.set("sig_nonce", "");
      rec.set("sig_at", 0);
      rec.set("sig_expires", 0);
      rec.set("signature", "");
    }
    txApp.save(rec);

    status = 200;
    resp = {
      ok: true,
      message_id: rec.id,
      status: "queued",
      body: nextBody,
      choice: nextChoice,
    };
  });

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/session/end", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const sessionID = String(body.session_id || "").trim();
  if (!sessionID) {
    return e.json(400, { error: "session_id_required" });
  }

  let status = 500;
  let resp = { error: "session_end_failed" };

  $app.runInTransaction((txApp) => {
    let sess;
    try {
      sess = txApp.findRecordById("sessions", sessionID);
    } catch (_) {
      status = 404;
      resp = { error: "session_not_found" };
      return;
    }

    sess.set("state", "ended");
    txApp.save(sess);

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

    status = 200;
    resp = { ok: true };
  });

  if (status === 200) {
    util.writeAudit($app, "session.end", util.actorLabel(e), sessionID, "ended session");
  }

  return e.json(status, resp);
});

routerAdd("POST", "/api/cote/sessions/clear-stale", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const workspaceID = String(body.workspace_id || "").trim();

  let ended = 0;

  $app.runInTransaction((txApp) => {
    const staleSessions = txApp.findRecordsByFilter(
      "sessions",
      'state = "stale"',
      "",
      500,
      0
    ) || [];

    const projWsCache = {};
    for (let i = 0; i < staleSessions.length; i++) {
      const s = staleSessions[i];
      if (workspaceID) {
        const pid = s.getString("project");
        let pws = projWsCache[pid];
        if (pws === undefined) {
          try {
            const proj = txApp.findRecordById("projects", pid);
            pws = proj ? proj.getString("workspace") : "";
          } catch (_) {
            pws = "";
          }
          projWsCache[pid] = pws;
        }
        if (pws !== workspaceID) {
          continue;
        }
      }

      s.set("state", "ended");
      txApp.save(s);
      ended++;

      const openReqs = txApp.findRecordsByFilter(
        "requests",
        'session = {:sid} && status = "open"',
        "",
        100,
        0,
        { sid: s.id }
      ) || [];
      for (let j = 0; j < openReqs.length; j++) {
        openReqs[j].set("status", "closed");
        txApp.save(openReqs[j]);
      }
    }
  });

  util.writeAudit(
    $app,
    "session.clear_stale",
    util.actorLabel(e),
    workspaceID || "all",
    "ended=" + ended
  );

  return e.json(200, { ok: true, ended: ended });
});

routerAdd("POST", "/api/cote/lease", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const questions = require(`${__hooks}/lib/questions.js`);
  const node = util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const harnessSessionID = String(body.harness_session_id || "").trim();
  const projectKey = String(body.project_key || "").trim();
  let limit = parseInt(String(body.limit || "5"), 10);
  if (isNaN(limit) || limit < 1) {
    limit = 5;
  }
  if (limit > 10) {
    limit = 10;
  }

  // With request_id, only the answer to that question: a session is waiting for it.
  const waitFor = String(body.request_id || "").trim();

  if (!harnessSessionID) {
    return e.json(200, { session_id: "", lease_gen: "", messages: [] });
  }

  let resp = { session_id: "", lease_gen: "", messages: [] };
  let requestOpen = false;

  $app.runInTransaction((txApp) => {
    let sess = null;
    if (projectKey) {
      const wsID = node.getString("workspace");
      const projs = txApp.findRecordsByFilter(
        "projects",
        "workspace = {:ws} && key = {:key}",
        "",
        1,
        0,
        { ws: wsID, key: projectKey }
      );
      if (!projs || projs.length === 0) {
        return;
      }
      const sessMatches = txApp.findRecordsByFilter(
        "sessions",
        'node = {:node} && harness_session_id = {:sid} && project = {:proj} && state != "ended"',
        "",
        1,
        0,
        { node: node.id, sid: harnessSessionID, proj: projs[0].id }
      );
      if (sessMatches && sessMatches.length > 0) {
        sess = sessMatches[0];
      }
    } else {
      const sessMatches = txApp.findRecordsByFilter(
        "sessions",
        'node = {:node} && harness_session_id = {:sid} && state != "ended"',
        "",
        1,
        0,
        { node: node.id, sid: harnessSessionID }
      );
      if (sessMatches && sessMatches.length > 0) {
        sess = sessMatches[0];
      }
    }

    if (!sess) {
      return;
    }

    const nowMs = Date.now();
    const nowStr = new DateTime(new Date(nowMs).toISOString()).string();

    // 1. Expire queued messages past expires
    const expiredQueued = txApp.findRecordsByFilter(
      "messages",
      'session = {:sid} && status = "queued" && expires != "" && expires < {:now}',
      "",
      500,
      0,
      { sid: sess.id, now: nowStr }
    );
    for (let i = 0; i < expiredQueued.length; i++) {
      expiredQueued[i].set("status", "expired");
      txApp.save(expiredQueued[i]);
    }

    // 2. Mark expired leases as ambiguous (never silently redelivered)
    const expiredLeased = txApp.findRecordsByFilter(
      "messages",
      'session = {:sid} && status = "leased" && lease_until != "" && lease_until < {:now}',
      "",
      500,
      0,
      { sid: sess.id, now: nowStr }
    );
    for (let i = 0; i < expiredLeased.length; i++) {
      expiredLeased[i].set("status", "ambiguous");
      txApp.save(expiredLeased[i]);
    }

    // 3. Fetch due queued messages ordered by +seq, prioritizing kind === "stop"
    let queued;
    if (waitFor) {
      let request = null;
      try {
        request = txApp.findRecordById("requests", waitFor);
      } catch (_) {
        // unknown: answered below as a question that isn't open
      }
      if (!request || request.getString("session") !== sess.id) {
        return;
      }
      requestOpen = request.getString("status") === "open";
      questions.markWaiting($app, waitFor);
      // "leased" too: the reply to an earlier check may have been lost. The CLI shows no message twice.
      queued = txApp.findRecordsByFilter(
        "messages",
        'session = {:sid} && request = {:rid} && kind = "answer" && (status = "queued" || status = "leased")',
        "+seq",
        1,
        0,
        { sid: sess.id, rid: waitFor }
      );
    } else {
      queued = txApp
        .findRecordsByFilter(
          "messages",
          // What was written for another project waits until the session is back there. A stop is for the session itself.
          'session = {:sid} && status = "queued" && (project = "" || project = {:proj} || kind = "stop")',
          "+seq",
          100,
          0,
          { sid: sess.id, proj: sess.getString("project") }
        )
        .filter((m) => !questions.isWaitedFor($app, m.getString("request")));
    }
    if (!queued || queued.length === 0) {
      resp = { session_id: sess.id, lease_gen: "", messages: [] };
      return;
    }

    const stops = [];
    const others = [];
    for (let i = 0; i < queued.length; i++) {
      if (queued[i].getString("kind") === "stop") {
        stops.push(queued[i]);
      } else {
        others.push(queued[i]);
      }
    }
    const ordered = stops.concat(others).slice(0, limit);

    const leaseGen = util.randomCode(16);
    const leaseUntil = new DateTime(new Date(nowMs + 60 * 1000).toISOString());
    const out = [];

    for (let i = 0; i < ordered.length; i++) {
      const m = ordered[i];
      m.set("status", "leased");
      m.set("lease_gen", leaseGen);
      m.set("lease_until", leaseUntil);
      txApp.save(m);

      out.push({
        id: m.id,
        kind: m.getString("kind"),
        body: m.getString("body"),
        choice: m.getString("choice"),
        question: questions.questionText(txApp, m),
        seq: m.getInt("seq"),
        created: m.getString("created"),
        sig_version: m.getString("sig_version"),
        sig_key_id: m.getString("sig_key_id"),
        sig_nonce: m.getString("sig_nonce"),
        sig_at: m.getInt("sig_at"),
        sig_expires: m.getInt("sig_expires"),
        signature: m.getString("signature"),
      });
    }

    resp = {
      session_id: sess.id,
      lease_gen: leaseGen,
      messages: out,
    };
  });

  if (waitFor) {
    resp.request_open = requestOpen;
    resp.console_open = questions.consoleOpen($app);
  }
  return e.json(200, resp);
});

routerAdd("POST", "/api/cote/ack", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const node = util.nodeOrDeny(e);

  const body = e.requestInfo().body || {};
  const rawIDs = Array.isArray(body.message_ids) ? body.message_ids : [];
  const leaseGen = String(body.lease_gen || "").trim();

  const ids = [];
  const seen = {};
  for (let i = 0; i < rawIDs.length; i++) {
    const id = String(rawIDs[i] || "").trim();
    if (id && !seen[id]) {
      seen[id] = true;
      ids.push(id);
    }
  }

  if (ids.length === 0 || !leaseGen) {
    return e.json(400, { error: "message_ids_and_lease_gen_required" });
  }

  let status = 500;
  let resp = { error: "ack_failed" };

  $app.runInTransaction((txApp) => {
    const records = [];
    for (let i = 0; i < ids.length; i++) {
      let rec;
      try {
        rec = txApp.findRecordById("messages", ids[i]);
      } catch (_) {
        status = 409;
        resp = { error: "lease_generation_mismatch" };
        return;
      }

      let sess;
      try {
        sess = txApp.findRecordById("sessions", rec.getString("session"));
      } catch (_) {
        status = 403;
        resp = { error: "forbidden" };
        return;
      }

      if (sess.getString("node") !== node.id) {
        status = 403;
        resp = { error: "forbidden" };
        return;
      }

      if (rec.getString("status") !== "leased" || rec.getString("lease_gen") !== leaseGen) {
        status = 409;
        resp = { error: "lease_generation_mismatch" };
        return;
      }

      records.push(rec);
    }

    for (let i = 0; i < records.length; i++) {
      records[i].set("status", "acked");
      txApp.save(records[i]);
    }

    status = 200;
    resp = { acked: records.length };
  });

  return e.json(status, resp);
});
