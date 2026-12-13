/// <reference path="../pb_data/types.d.ts" />

onBootstrap((e) => {
  e.next();

  // Only generate a setup link when running `serve` (not CLI subcommands like `superuser upsert`).
  const args = $os.args ? $os.args.slice(1) : [];
  if (!args.includes("serve")) {
    return;
  }

  // Ensure app migrations (pb_migrations/*.js) have run before querying setup_tokens.
  e.app.runAllMigrations();

  const util = require(`${__hooks}/lib/util.js`);
  const localNoMFA = util.isLocalNoMFA(e.app);

  // Sync users MFA mode with COTE_LOCAL_NO_MFA (loopback-only; auto-restores MFA otherwise).
  const usersCol = e.app.findCollectionByNameOrId("users");
  if (localNoMFA) {
    if (usersCol.mfa.enabled) {
      usersCol.mfa.enabled = false;
      e.app.save(usersCol);
    }
    console.log("LOCAL MODE: COTE_LOCAL_NO_MFA=1 active on loopback (password-only owner login).");
  } else {
    if (!usersCol.mfa.enabled || usersCol.mfa.rule !== "") {
      usersCol.mfa.enabled = true;
      usersCol.mfa.rule = "";
      e.app.save(usersCol);
    }
  }

  if (e.app.countRecords("users") > 0) {
    return;
  }

  const unused = e.app.findRecordsByFilter("setup_tokens", "used = false", "", 1, 0);
  if (unused && unused.length > 0) {
    return;
  }

  const token = util.randomCode(32);

  const col = e.app.findCollectionByNameOrId("setup_tokens");
  const rec = new Record(col);
  rec.set("token_hash", util.sha256hex(token));
  rec.set("used", false);
  e.app.save(rec);

  const rawURL = $os.getenv("APP_URL") || e.app.settings().meta.appURL || "http://127.0.0.1:8090";
  const appURL = String(rawURL).replace(/\/+$/, "");
  console.log("SETUP LINK: " + appURL + "/#/setup/" + token);
});

routerAdd("GET", "/api/cote/setup/smtp-check", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const info = e.requestInfo();
  const token = (e.request.header.get("X-Setup-Token") || (info.query && info.query["token"]) || "").trim();

  if (!token) {
    return e.json(403, { error: "invalid_token" });
  }
  if ($app.countRecords("users") > 0) {
    return e.json(403, { error: "already_initialized" });
  }

  const hash = util.sha256hex(token);
  const matches = $app.findRecordsByFilter(
    "setup_tokens",
    "token_hash = {:hash} && used = false",
    "",
    1,
    0,
    { hash: hash }
  );
  if (!matches || matches.length === 0) {
    return e.json(403, { error: "invalid_token" });
  }

  const settings = $app.settings();
  const localNoMFA = util.isLocalNoMFA($app);
  if (!localNoMFA && (!settings.smtp.enabled || !settings.smtp.host)) {
    return e.json(412, { error: "smtp_required" });
  }

  const senderAddr = settings.meta.senderAddress || "noreply@example.com";
  const senderName = settings.meta.senderName || "AgentCote";

  try {
    const message = new MailerMessage({
      from: { address: senderAddr, name: senderName },
      to: [{ address: senderAddr }],
      subject: "AgentCote SMTP check",
      text: "SMTP configuration verified for AgentCote owner MFA.",
    });
    $app.newMailClient().send(message);
  } catch (err) {
    return e.json(502, { error: "smtp_failed", detail: String(err) });
  }

  return e.json(200, { ok: true });
});

routerAdd("POST", "/api/cote/setup", (e) => {
  const util = require(`${__hooks}/lib/util.js`);
  const body = e.requestInfo().body || {};

  const settings = $app.settings();
  const localNoMFA = util.isLocalNoMFA($app);
  if (!localNoMFA && (!settings.smtp.enabled || !settings.smtp.host)) {
    return e.json(412, { error: "smtp_required" });
  }

  const token = String(body.token || "").trim();
  const email = String(body.email || "").trim();
  const password = String(body.password || "");
  const name = String(body.name || "").trim();

  if (!token) {
    return e.json(403, { error: "invalid_token" });
  }
  if (!email || !password) {
    return e.json(400, { error: "email_and_password_required" });
  }

  const hash = util.sha256hex(token);
  let status = 500;
  let resp = { error: "setup_failed" };

  $app.runInTransaction((txApp) => {
    if (txApp.countRecords("users") > 0) {
      status = 403;
      resp = { error: "already_initialized" };
      return;
    }

    const matches = txApp.findRecordsByFilter(
      "setup_tokens",
      "token_hash = {:hash} && used = false",
      "",
      1,
      0,
      { hash: hash }
    );
    if (!matches || matches.length === 0) {
      status = 403;
      resp = { error: "invalid_token" };
      return;
    }

    const tokRec = matches[0];
    const usersCol = txApp.findCollectionByNameOrId("users");
    const user = new Record(usersCol);
    user.set("email", email);
    user.set("name", name || "Owner");
    user.set("verified", true);
    user.setPassword(password);
    txApp.save(user);

    tokRec.set("used", true);
    txApp.save(tokRec);

    let workspacesCreated = 0;
    if (Array.isArray(body.workspaces)) {
      const palette = ["#2563eb", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#db2777"];
      const wsCol = txApp.findCollectionByNameOrId("workspaces");
      const seenNames = {};
      for (let i = 0; i < body.workspaces.length && workspacesCreated < 20; i++) {
        const wsName = String(body.workspaces[i] || "").trim().slice(0, 100);
        if (!wsName) {
          continue;
        }
        const key = wsName.toLowerCase();
        if (seenNames[key]) {
          continue;
        }
        seenNames[key] = true;

        const ws = new Record(wsCol);
        ws.set("name", wsName);
        ws.set("color", palette[workspacesCreated % palette.length]);
        ws.set("status_interval_min", 30);
        txApp.save(ws);
        workspacesCreated++;
      }
    }

    status = 200;
    resp = {
      ok: true,
      user_id: user.id,
      mfa_required: !localNoMFA,
      workspaces_created: workspacesCreated,
      message: localNoMFA
        ? "Owner created (localhost password-only mode). Sign in with your email and password."
        : "Owner created. MFA (password + email OTP) is required at first login.",
    };
  });

  return e.json(status, resp);
});
