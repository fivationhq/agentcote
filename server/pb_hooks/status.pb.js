/// <reference path="../pb_data/types.d.ts" />

routerAdd("GET", "/api/cote/status", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const ownerCount = $app.countRecords("users");
  const workspacesCount = $app.countRecords("workspaces");

  const activeNodes = $app.findRecordsByFilter("nodes", "revoked = false", "", 500, 0) || [];
  const revokedNodes = $app.findRecordsByFilter("nodes", "revoked = true", "", 500, 0) || [];
  const activeProjects = $app.findRecordsByFilter("projects", "archived = false", "", 500, 0) || [];
  const activeSessions = $app.findRecordsByFilter("sessions", 'state != "ended"', "", 500, 0) || [];
  const totalSessions = $app.countRecords("sessions");

  const harnessSet = {};
  const harnessesEnrolled = [];
  for (let i = 0; i < activeNodes.length; i++) {
    const h = activeNodes[i].getString("harness");
    if (h && !harnessSet[h]) {
      harnessSet[h] = true;
      harnessesEnrolled.push(h);
    }
  }
  harnessesEnrolled.sort();

  const localNoMFA = util.isLocalNoMFA($app);
  const settings = $app.settings();
  const smtpConfigured = Boolean(settings.smtp && settings.smtp.enabled && settings.smtp.host);
  let totpConfigured = false;
  try {
    totpConfigured = $app.countRecords("totp_secrets") > 0;
  } catch (_) {
    totpConfigured = false;
  }
  const mfaMode = localNoMFA
    ? "local_password_only"
    : totpConfigured && smtpConfigured
      ? "mfa_totp_and_otp"
      : totpConfigured
        ? "mfa_totp"
        : "mfa_otp";
  const backupsS3Configured = Boolean(
    settings.backups &&
      settings.backups.s3 &&
      settings.backups.s3.enabled &&
      settings.backups.s3.bucket
  );

  const checks = [
    {
      id: "owner",
      label: "Owner account",
      ok: ownerCount > 0,
      required: true,
      detail: ownerCount > 0 ? "Owner account configured" : "No owner account found",
      action: null,
    },
    {
      id: "auth_mode",
      label: "Authentication mode",
      ok: localNoMFA || totpConfigured || smtpConfigured,
      required: true,
      detail: localNoMFA
        ? "Local loopback password-only mode"
        : totpConfigured && smtpConfigured
          ? "Password + Authenticator TOTP MFA (email OTP fallback enabled)"
          : totpConfigured
            ? "Password + Authenticator TOTP MFA enabled"
            : smtpConfigured
              ? "Password + email OTP MFA enabled"
              : "Configure Authenticator TOTP or SMTP for MFA",
      action: null,
    },
    {
      id: "workspaces",
      label: "Workspaces",
      ok: workspacesCount > 0,
      required: true,
      detail:
        workspacesCount > 0
          ? workspacesCount + " workspace(s) configured"
          : "Create at least one workspace",
      action: workspacesCount > 0 ? null : { label: "Create workspace", route: "#/workspaces" },
    },
    {
      id: "nodes",
      label: "Enrolled nodes",
      ok: activeNodes.length > 0,
      required: true,
      detail:
        activeNodes.length > 0
          ? activeNodes.length + " active node(s) enrolled"
          : "Enroll a machine with `cote enroll`",
      action: activeNodes.length > 0 ? null : { label: "Enroll node", route: "#/enroll" },
    },
    {
      id: "projects",
      label: "Projects",
      ok: activeProjects.length > 0,
      required: true,
      detail:
        activeProjects.length > 0
          ? activeProjects.length + " active project(s) registered"
          : "Register a project with `cote add`",
      action: activeProjects.length > 0 ? null : { label: "View board", route: "#/" },
    },
    {
      id: "sessions",
      label: "Active sessions",
      ok: activeSessions.length > 0,
      required: false,
      detail:
        activeSessions.length > 0
          ? activeSessions.length + " active session(s) reporting"
          : "No active sessions yet",
      action: null,
    },
    {
      id: "backups_s3",
      label: "S3 backups",
      ok: backupsS3Configured,
      required: false,
      detail: backupsS3Configured
        ? "Daily S3 backups enabled"
        : "S3 backups not configured (optional locally)",
      action: null,
    },
  ];

  let signingEnabled = false;
  let signingKeyID = "";
  try {
    const skRecs = $app.findRecordsByFilter("signing_keys", "id != ''", "-rotated_at", 1, 0) || [];
    if (skRecs.length > 0) {
      signingEnabled = true;
      signingKeyID = skRecs[0].getString("key_id");
    }
  } catch (_) {
    // ignore
  }
  const formattedKeyID =
    signingKeyID.length === 16
      ? signingKeyID.slice(0, 4) +
        "-" +
        signingKeyID.slice(4, 8) +
        "-" +
        signingKeyID.slice(8, 12) +
        "-" +
        signingKeyID.slice(12, 16)
      : signingKeyID;
  checks.push({
    id: "control_signing",
    label: "Control signing",
    ok: signingEnabled,
    required: false,
    detail: signingEnabled
      ? "Ed25519 control signing enabled (" + formattedKeyID + ")"
      : "Unsigned control messages (optional — enable in Account)",
    action: signingEnabled ? null : { label: "Enable signing", route: "#/account" },
  });

  let ready = true;
  for (let i = 0; i < checks.length; i++) {
    if (checks[i].required && !checks[i].ok) {
      ready = false;
      break;
    }
  }

  return e.json(200, {
    ready: ready,
    mfa_mode: mfaMode,
    totp_configured: totpConfigured,
    smtp_configured: smtpConfigured,
    backups_s3_configured: backupsS3Configured,
    signing_enabled: signingEnabled,
    signing_key_id: signingKeyID,
    counts: {
      workspaces: workspacesCount,
      active_nodes: activeNodes.length,
      revoked_nodes: revokedNodes.length,
      projects: activeProjects.length,
      active_sessions: activeSessions.length,
      total_sessions: totalSessions,
    },
    harnesses_enrolled: harnessesEnrolled,
    checks: checks,
  });
});

routerAdd("GET", "/api/cote/version", (e) => {
  return e.json(200, {
    server_version: require(`${__hooks}/lib/util.js`).serverVersion(),
    latest_cli_version: String($os.getenv("COTE_LATEST_CLI_VERSION") || "").trim(),
    release_repo: "fivationhq/agentcote",
  });
});

routerAdd("GET", "/api/cote/debug", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  e.response.header().set("Cache-Control", "no-store");

  const localNoMFA = util.isLocalNoMFA($app);
  const settings = $app.settings();
  const smtpConfigured = Boolean(settings.smtp && settings.smtp.enabled && settings.smtp.host);
  let totpConfigured = false;
  try {
    totpConfigured = $app.countRecords("totp_secrets") > 0;
  } catch (_) {
    totpConfigured = false;
  }
  const mfaMode = localNoMFA
    ? "local_password_only"
    : totpConfigured && smtpConfigured
      ? "mfa_totp_and_otp"
      : totpConfigured
        ? "mfa_totp"
        : "mfa_otp";

  const rawStale = $os.getenv("COTE_STALE_MIN") || $os.getenv("HUB_STALE_MIN");
  let staleThresholdMin = 60;
  if (rawStale !== undefined && rawStale !== null && String(rawStale).trim() !== "") {
    const parsed = parseInt(String(rawStale), 10);
    if (!isNaN(parsed) && parsed >= 0) {
      staleThresholdMin = parsed;
    }
  }

  const statuses = ["queued", "leased", "acked", "expired", "cancelled", "ambiguous"];
  const queueCounts = {};
  for (let i = 0; i < statuses.length; i++) {
    const st = statuses[i];
    try {
      const recs = $app.findRecordsByFilter("messages", "status = {:st}", "", 500, 0, { st: st }) || [];
      queueCounts[st] = recs.length;
    } catch (_) {
      queueCounts[st] = 0;
    }
  }

  const projectsByID = {};
  try {
    const allProjects = $app.findRecordsByFilter("projects", "id != ''", "", 500, 0) || [];
    for (let i = 0; i < allProjects.length; i++) {
      projectsByID[allProjects[i].id] = allProjects[i].getString("title");
    }
  } catch (_) {
    // ignore
  }

  const nodesByID = {};
  const nodesList = [];
  try {
    const activeNodes = $app.findRecordsByFilter("nodes", "revoked = false", "-last_seen", 30, 0) || [];
    for (let i = 0; i < activeNodes.length; i++) {
      const n = activeNodes[i];
      nodesByID[n.id] = {
        machine: n.getString("machine"),
        harness: n.getString("harness"),
      };
      nodesList.push({
        id: n.id,
        machine: n.getString("machine"),
        harness: n.getString("harness"),
        workspace_id: n.getString("workspace"),
        last_seen: n.getString("last_seen"),
        has_api_token: Boolean(n.getString("api_token_hash")),
        mode_cap: n.getString("mode_cap"),
        signing_policy: n.getString("signing_policy"),
      });
    }
  } catch (_) {
    // ignore
  }

  const recentSessions = [];
  try {
    const sessRecs = $app.findRecordsByFilter("sessions", "id != ''", "-last_event_at", 15, 0) || [];
    for (let i = 0; i < sessRecs.length; i++) {
      const s = sessRecs[i];
      const pid = s.getString("project");
      const nid = s.getString("node");
      const nInfo = nodesByID[nid] || {};
      recentSessions.push({
        id: s.id,
        project_id: pid,
        project_title: projectsByID[pid] || "",
        node_id: nid,
        machine: nInfo.machine || "",
        harness: nInfo.harness || "",
        state: s.getString("state"),
        last_event_at: s.getString("last_event_at"),
        updated: s.getString("updated"),
      });
    }
  } catch (_) {
    // ignore
  }

  const recentMessages = [];
  try {
    const msgRecs = $app.findRecordsByFilter("messages", "id != ''", "-created", 15, 0) || [];
    for (let i = 0; i < msgRecs.length; i++) {
      const m = msgRecs[i];
      const bodyStr = m.getString("body") || "";
      recentMessages.push({
        id: m.id,
        session_id: m.getString("session"),
        kind: m.getString("kind"),
        status: m.getString("status"),
        created: m.getString("created"),
        lease_until: m.getString("lease_until"),
        expires: m.getString("expires"),
        body_len: bodyStr.length,
        signed: m.getString("sig_version") === "v1",
      });
    }
  } catch (_) {
    // ignore
  }

  let debugSigningEnabled = false;
  let debugSigningKeyID = "";
  try {
    const skRecs = $app.findRecordsByFilter("signing_keys", "id != ''", "-rotated_at", 1, 0) || [];
    if (skRecs.length > 0) {
      debugSigningEnabled = true;
      debugSigningKeyID = skRecs[0].getString("key_id");
    }
  } catch (_) {
    // ignore
  }

  return e.json(200, {
    server_version: require(`${__hooks}/lib/util.js`).serverVersion(),
    mfa_mode: mfaMode,
    signing_enabled: debugSigningEnabled,
    signing_key_id: debugSigningKeyID,
    stale_threshold_min: staleThresholdMin,
    now: new Date().toISOString(),
    queue_counts: queueCounts,
    recent_sessions: recentSessions,
    recent_messages: recentMessages,
    nodes: nodesList,
  });
});

routerAdd("POST", "/api/cote/webhooks/test", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  const body = e.requestInfo().body || {};
  const webhookID = String(body.webhook_id || "").trim();
  if (!webhookID) {
    return e.json(400, { error: "webhook_id_required" });
  }

  let wh = null;
  try {
    wh = $app.findRecordById("alert_webhooks", webhookID);
  } catch (_) {
    wh = null;
  }
  if (!wh) {
    return e.json(404, { error: "webhook_not_found" });
  }

  const res = util.sendWebhook($app, wh, "test", {
    webhook_id: wh.id,
    webhook_name: wh.getString("name"),
    message: "Test alert from AgentCote",
  });

  return e.json(200, {
    ok: res.ok,
    status_code: res.status_code,
    detail: res.detail,
  });
});

routerAdd("GET", "/api/cote/export", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  util.ownerOrDeny(e);

  e.response.header().set("Cache-Control", "no-store");

  const parseJSONField = (rec, field, fallback) => {
    try {
      const raw = rec.getString(field);
      if (!raw) return fallback;
      return JSON.parse(raw);
    } catch (_) {
      return fallback;
    }
  };

  const workspaces = [];
  try {
    const recs = $app.findRecordsByFilter("workspaces", "id != ''", "+name", 500, 0) || [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      workspaces.push({
        id: r.id,
        name: r.getString("name"),
        color: r.getString("color"),
        status_interval_min: r.getInt("status_interval_min"),
      });
    }
  } catch (_) {
    // ignore
  }

  const projects = [];
  try {
    const recs = $app.findRecordsByFilter("projects", "id != ''", "+key", 1000, 0) || [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      projects.push({
        id: r.id,
        workspace: r.getString("workspace"),
        key: r.getString("key"),
        title: r.getString("title"),
        goal: r.getString("goal"),
        status: r.getString("status"),
        env: r.getString("env"),
        archived: r.getBool("archived"),
        pinned: r.getBool("pinned"),
        links: parseJSONField(r, "links", null),
        tags: parseJSONField(r, "tags", null),
        status_interval_min: r.getInt("status_interval_min"),
      });
    }
  } catch (_) {
    // ignore
  }

  const sessions = [];
  try {
    const recs = $app.findRecordsByFilter("sessions", "id != ''", "-last_event_at", 1000, 0) || [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      sessions.push({
        id: r.id,
        node: r.getString("node"),
        project: r.getString("project"),
        harness_session_id: r.getString("harness_session_id"),
        state: r.getString("state"),
        last_event_at: r.getString("last_event_at"),
        status_interval_min: r.getInt("status_interval_min"),
      });
    }
  } catch (_) {
    // ignore
  }

  const recentEvents = [];
  try {
    const recs = $app.findRecordsByFilter("events", "id != ''", "-at", 500, 0) || [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      recentEvents.push({
        id: r.id,
        session: r.getString("session"),
        type: r.getString("type"),
        payload: parseJSONField(r, "payload", null),
        truncated: r.getBool("truncated"),
        at: r.getString("at"),
      });
    }
  } catch (_) {
    // ignore
  }

  const recentMessages = [];
  try {
    const recs = $app.findRecordsByFilter("messages", "id != ''", "-id", 200, 0) || [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      recentMessages.push({
        id: r.id,
        session: r.getString("session"),
        request: r.getString("request"),
        kind: r.getString("kind"),
        body: r.getString("body"),
        choice: r.getString("choice"),
        seq: r.getInt("seq"),
        status: r.getString("status"),
        origin: r.getString("origin"),
        expires: r.getString("expires"),
      });
    }
  } catch (_) {
    // ignore
  }

  const nodes = [];
  try {
    const recs = $app.findRecordsByFilter("nodes", "id != ''", "-last_seen", 500, 0) || [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      nodes.push({
        id: r.id,
        machine: r.getString("machine"),
        label: r.getString("label"),
        harness: r.getString("harness"),
        workspace: r.getString("workspace"),
        mode_cap: r.getString("mode_cap"),
        cli_version: r.getString("cli_version"),
        revoked: r.getBool("revoked"),
        last_seen: r.getString("last_seen"),
      });
    }
  } catch (_) {
    // ignore
  }

  const auditLogs = [];
  try {
    const recs = $app.findRecordsByFilter("audit_logs", "id != ''", "-at", 200, 0) || [];
    for (let i = 0; i < recs.length; i++) {
      const r = recs[i];
      auditLogs.push({
        id: r.id,
        action: r.getString("action"),
        actor: r.getString("actor"),
        target: r.getString("target"),
        detail: r.getString("detail"),
        at: r.getString("at"),
      });
    }
  } catch (_) {
    // ignore
  }

  return e.json(200, {
    exported_at: new Date().toISOString(),
    server_version: require(`${__hooks}/lib/util.js`).serverVersion(),
    workspaces: workspaces,
    projects: projects,
    sessions: sessions,
    recent_events: recentEvents,
    recent_messages: recentMessages,
    nodes: nodes,
    audit_logs: auditLogs,
    ...require(`${__hooks}/lib/portfolio.js`).exportRows($app),
  });
});
