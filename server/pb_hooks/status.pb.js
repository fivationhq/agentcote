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
    server_version: String($os.getenv("COTE_VERSION") || "1.0.0").trim(),
    latest_cli_version: String($os.getenv("COTE_LATEST_CLI_VERSION") || "").trim(),
    release_repo: "fivationhq/agentcote",
  });
});
