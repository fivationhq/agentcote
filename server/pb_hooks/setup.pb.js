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
