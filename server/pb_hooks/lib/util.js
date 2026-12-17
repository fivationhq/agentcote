const ALPHABET = "ABCDEFGHJKMNPQRSTUVWXYZ23456789";

function randomCode(len) {
  return $security.randomStringWithAlphabet(len, ALPHABET);
}

function sha256hex(s) {
  return $security.sha256(String(s));
}

function utf8ByteLength(str) {
  let bytes = 0;
  for (let i = 0; i < str.length; i++) {
    const code = str.charCodeAt(i);
    if (code <= 0x7f) {
      bytes += 1;
    } else if (code <= 0x7ff) {
      bytes += 2;
    } else if (code >= 0xd800 && code <= 0xdbff) {
      // Surrogate pair (4 UTF-8 bytes)
      bytes += 4;
      i++;
    } else {
      bytes += 3;
    }
  }
  return bytes;
}

function sliceUTF8(str, maxBytes) {
  let bytes = 0;
  let end = 0;
  for (let i = 0; i < str.length; i++) {
    const code = str.charCodeAt(i);
    let step = 1;
    let charBytes = 1;
    if (code <= 0x7f) {
      charBytes = 1;
    } else if (code <= 0x7ff) {
      charBytes = 2;
    } else if (code >= 0xd800 && code <= 0xdbff) {
      charBytes = 4;
      step = 2;
    } else {
      charBytes = 3;
    }
    if (bytes + charBytes > maxBytes) {
      break;
    }
    bytes += charBytes;
    end = i + step;
    if (step === 2) {
      i++;
    }
  }
  return str.slice(0, end);
}

function truncateJSON(obj, maxBytes) {
  const limit = maxBytes || 4096;
  const encoded = JSON.stringify(obj === undefined ? null : obj);
  if (utf8ByteLength(encoded) <= limit) {
    return { value: obj, truncated: false };
  }

  const wrapperOverhead = utf8ByteLength(JSON.stringify({ _truncated: true, preview: "" }));
  const budget = Math.max(0, limit - wrapperOverhead);

  // Binary search on raw prefix length so JSON-escaped preview fits strictly within limit.
  let lo = 0;
  let hi = Math.min(encoded.length, budget);
  let best = "";
  while (lo <= hi) {
    const mid = Math.floor((lo + hi) / 2);
    const candidate = sliceUTF8(encoded, mid);
    const wrapped = JSON.stringify({ _truncated: true, preview: candidate });
    if (utf8ByteLength(wrapped) <= limit) {
      best = candidate;
      lo = mid + 1;
    } else {
      hi = mid - 1;
    }
  }

  return {
    value: { _truncated: true, preview: best },
    truncated: true,
  };
}

function resolveNodeFromToken(e) {
  if (!e || !e.request) {
    return null;
  }
  let rawTok = String(e.request.header.get("X-Cote-Node-Token") || "").trim();
  if (!rawTok) {
    const authHeader = String(e.request.header.get("Authorization") || "").trim();
    if (authHeader.toLowerCase().startsWith("bearer ")) {
      const candidate = authHeader.slice(7).trim();
      if (candidate.startsWith("cote_nt_")) {
        rawTok = candidate;
      }
    }
  }
  if (!rawTok || !rawTok.startsWith("cote_nt_")) {
    return null;
  }
  const hash = sha256hex(rawTok);
  const matches = $app.findRecordsByFilter(
    "nodes",
    "api_token_hash = {:h}",
    "",
    1,
    0,
    { h: hash }
  );
  if (!matches || matches.length === 0) {
    return null;
  }
  const node = matches[0];
  if (node.getBool("revoked")) {
    throw new UnauthorizedError("node revoked", {});
  }
  return node;
}

function nodeOrDeny(e) {
  if (e && e.auth && e.auth.collection().name === "nodes") {
    if (e.auth.getBool("revoked")) {
      throw new UnauthorizedError("node revoked", {});
    }
    return e.auth;
  }
  const tokNode = resolveNodeFromToken(e);
  if (tokNode) {
    return tokNode;
  }
  throw new UnauthorizedError("node authentication required", {});
}

function ownerOrDeny(e) {
  if (!e || !e.auth) {
    throw new UnauthorizedError("authentication required", {});
  }
  if (e.auth.collection().name !== "users") {
    throw new ForbiddenError("owner access required", {});
  }
  return e.auth;
}

const LOOPBACK_URL_RE = /^http:\/\/(127\.0\.0\.1|localhost|\[::1\])(:\d+)?(\/.*)?$/i;
const LOOPBACK_ADDR_RE = /^(127\.0\.0\.1|localhost|\[::1\]):\d+$/i;

function isLocalNoMFA(app) {
  if ($os.getenv("COTE_LOCAL_NO_MFA") !== "1" && $os.getenv("HUB_LOCAL_NO_MFA") !== "1") {
    return false;
  }
  if ($os.getenv("FLY_APP_NAME")) {
    return false;
  }
  const a = app || $app;
  const rawURL = $os.getenv("APP_URL") || (a && a.settings().meta.appURL) || "http://127.0.0.1:8090";
  if (!LOOPBACK_URL_RE.test(String(rawURL).trim())) {
    return false;
  }
  const args = $os.args ? $os.args.slice(1) : [];
  for (let i = 0; i < args.length; i++) {
    const arg = String(args[i]);
    let addr = "";
    if (arg === "--http" && i + 1 < args.length) {
      addr = String(args[i + 1]).trim();
    } else if (arg.startsWith("--http=")) {
      addr = arg.slice("--http=".length).trim();
    }
    if (addr && !LOOPBACK_ADDR_RE.test(addr)) {
      return false;
    }
  }
  return true;
}

function writeAudit(app, action, actor, target, detail) {
  try {
    const a = app || $app;
    if (!a) return;
    const act = String(action || "").trim().slice(0, 60);
    if (!act) return;
    const col = a.findCollectionByNameOrId("audit_logs");
    const rec = new Record(col);
    rec.set("action", act);
    rec.set("actor", String(actor || "").trim().slice(0, 100));
    rec.set("target", String(target || "").trim().slice(0, 120));
    rec.set("detail", String(detail || "").trim().slice(0, 300));
    rec.set("at", new DateTime());
    a.save(rec);
  } catch (_) {
    // swallow audit errors so primary operations never fail
  }
}

// The hub's release version: COTE_VERSION env, else the COTE_VERSION file the image bakes in from VERSION.
function serverVersion() {
  const env = String($os.getenv("COTE_VERSION") || "").trim();
  if (env) return env;
  try {
    return toString($os.readFile(`${__hooks}/../COTE_VERSION`)).trim() || "dev";
  } catch (_) {
    return "dev";
  }
}

function actorLabel(e) {
  try {
    if (e && e.auth) {
      const col = e.auth.collection().name;
      if (col === "users") {
        return e.auth.getString("email") || ("user:" + e.auth.id);
      }
      if (col === "nodes") {
        return "node:" + (e.auth.getString("machine") || e.auth.id);
      }
      return col + ":" + e.auth.id;
    }
  } catch (_) {
    // ignore
  }
  return "system";
}

function extractNodeTelemetry(e, body) {
  let rawMode = "";
  let rawVer = "";
  let rawSigned = "";
  let rawInstall = "";
  try {
    if (e && e.request && e.request.header) {
      rawMode = String(e.request.header.get("X-Cote-Mode") || "").trim();
      rawVer = String(e.request.header.get("X-Cote-Version") || "").trim();
      rawSigned = String(e.request.header.get("X-Cote-Signed") || "").trim();
      rawInstall = String(e.request.header.get("X-Cote-Install") || "").trim().toLowerCase();
    }
  } catch (_) {
    // ignore
  }
  if (!rawMode && body && body.mode_cap !== undefined) {
    rawMode = String(body.mode_cap || "").trim();
  }
  if (!rawVer && body && body.cli_version !== undefined) {
    rawVer = String(body.cli_version || "").trim();
  }
  if (!rawSigned && body && body.signing_policy !== undefined) {
    rawSigned = String(body.signing_policy || "").trim();
  }
  const lowerMode = rawMode.toLowerCase();
  const modeCap = lowerMode === "monitor" || lowerMode === "control" ? lowerMode : "";
  const cliVersion = rawVer ? rawVer.slice(0, 40) : "";
  const lowerSigned = rawSigned.toLowerCase();
  const signingPolicy =
    lowerSigned === "required" || lowerSigned === "pinned" || lowerSigned === "off" ? lowerSigned : "";
  const installation = /^[0-9a-f]{32}$/.test(rawInstall) ? rawInstall : "";
  return { modeCap: modeCap, cliVersion: cliVersion, signingPolicy: signingPolicy, installation: installation };
}

function applyNodeTelemetry(nodeRec, telemetry) {
  if (!nodeRec || !telemetry) return false;
  let dirty = false;
  if (telemetry.modeCap && nodeRec.getString("mode_cap") !== telemetry.modeCap) {
    nodeRec.set("mode_cap", telemetry.modeCap);
    dirty = true;
  }
  if (telemetry.cliVersion && nodeRec.getString("cli_version") !== telemetry.cliVersion) {
    nodeRec.set("cli_version", telemetry.cliVersion);
    dirty = true;
  }
  if (telemetry.signingPolicy && nodeRec.getString("signing_policy") !== telemetry.signingPolicy) {
    nodeRec.set("signing_policy", telemetry.signingPolicy);
    dirty = true;
  }
  // Pinned on first set: a node can never switch to another machine's id. A reinstall
  // re-enrolls (new node), or the owner clears the field to let the next report set it.
  if (telemetry.installation && !nodeRec.getString("installation")) {
    nodeRec.set("installation", telemetry.installation);
    dirty = true;
  }
  return dirty;
}

const TEST_WEBHOOK_URL_RE = /^http:\/\/(127\.0\.0\.1|localhost)(:\d+)?(\/.*)?$/i;

function isValidWebhookURL(rawURL) {
  const s = String(rawURL || "").trim();
  if (!s) return false;
  if (/^https:\/\//i.test(s)) {
    return true;
  }
  if (($os.getenv("COTE_TEST") === "1" || $os.getenv("HUB_TEST") === "1") && TEST_WEBHOOK_URL_RE.test(s)) {
    return true;
  }
  return false;
}

function formatWebhookSummary(eventType, payload) {
  const p = payload || {};
  const parts = ["[AgentCote] " + String(eventType || "alert")];
  if (p.workspace_name) parts.push("workspace=" + p.workspace_name);
  if (p.project_title || p.project_key) parts.push("project=" + (p.project_title || p.project_key));
  if (p.machine) parts.push("machine=" + p.machine);
  const msg = p.summary || p.message || "";
  if (msg) parts.push(String(msg).slice(0, 500));
  return parts.join(" — ");
}

function sendWebhook(app, webhookRec, eventType, payload) {
  const a = app || $app;
  const now = new DateTime();
  const rawURL = String(webhookRec.getString("url") || "").trim();
  const kind = String(webhookRec.getString("kind") || "generic").trim().toLowerCase();

  if (!isValidWebhookURL(rawURL)) {
    try {
      webhookRec.set("last_status", "invalid_url");
      webhookRec.set("last_sent_at", now);
      a.save(webhookRec);
    } catch (_) {
      // ignore
    }
    return { ok: false, status_code: 0, detail: "invalid_url" };
  }

  const summary = formatWebhookSummary(eventType, payload);
  let bodyStr = "";
  const headers = {};

  if (kind === "slack") {
    headers["Content-Type"] = "application/json";
    bodyStr = JSON.stringify({ text: summary });
  } else if (kind === "discord") {
    headers["Content-Type"] = "application/json";
    bodyStr = JSON.stringify({ content: summary });
  } else if (kind === "ntfy") {
    headers["Content-Type"] = "text/plain; charset=utf-8";
    headers["Title"] = ("AgentCote: " + String(eventType || "alert")).slice(0, 100);
    bodyStr = summary;
  } else {
    headers["Content-Type"] = "application/json";
    const genericBody = {
      event: String(eventType || "alert"),
      timestamp: new Date().toISOString(),
    };
    const p = payload || {};
    for (const k in p) {
      if (Object.prototype.hasOwnProperty.call(p, k)) {
        genericBody[k] = p[k];
      }
    }
    bodyStr = JSON.stringify(genericBody);
  }

  let statusCode = 0;
  let ok = false;
  let detail = "";

  try {
    const res = $http.send({
      url: rawURL,
      method: "POST",
      body: bodyStr,
      headers: headers,
      timeout: 3,
    });
    statusCode = res && typeof res.statusCode === "number" ? res.statusCode : 0;
    ok = statusCode >= 200 && statusCode < 300;
    detail = ok ? ("HTTP " + statusCode) : ("HTTP " + statusCode);
  } catch (err) {
    statusCode = 0;
    ok = false;
    detail = ("error: " + String(err && err.message ? err.message : err)).slice(0, 100);
  }

  try {
    webhookRec.set("last_status", String(detail).slice(0, 100));
    webhookRec.set("last_sent_at", now);
    a.save(webhookRec);
  } catch (_) {
    // ignore save errors
  }

  return { ok: ok, status_code: statusCode, detail: detail };
}

function parseWebhookEvents(webhookRec) {
  try {
    const raw = webhookRec.getString("events");
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (Array.isArray(parsed)) {
      return parsed.map((v) => String(v || "").trim()).filter(Boolean);
    }
  } catch (_) {
    // ignore
  }
  return [];
}

function dispatchWebhooks(app, eventType, workspaceID, payload) {
  try {
    const a = app || $app;
    if (!a) return;
    const hooks = a.findRecordsByFilter("alert_webhooks", "enabled = true", "", 200, 0) || [];
    for (let i = 0; i < hooks.length; i++) {
      const wh = hooks[i];
      const whWs = wh.getString("workspace");
      if (whWs && workspaceID && whWs !== workspaceID) {
        continue;
      }
      if (whWs && !workspaceID) {
        continue;
      }
      const evs = parseWebhookEvents(wh);
      if (evs.length > 0 && !evs.includes(eventType) && !evs.includes("*")) {
        continue;
      }
      sendWebhook(a, wh, eventType, payload);
    }
  } catch (_) {
    // swallow errors so ingest/cron never fail
  }
}

const SECRET_VALUE_RE = /(sk-[A-Za-z0-9_-]{8,}|ghp_[A-Za-z0-9]{10,}|gho_[A-Za-z0-9]{10,}|github_pat_[A-Za-z0-9_]{10,}|hf_[A-Za-z0-9]{10,}|AIza[0-9A-Za-z_-]{15,}|cote_nt_[A-Za-z0-9_-]{8,}|xox[bp]-[A-Za-z0-9-]{8,}|Bearer\s+[A-Za-z0-9._-]{12,}|-----BEGIN\s+[A-Z ]+KEY-----|AKIA[0-9A-Z]{16})/;

function hasSecretPattern(val) {
  if (typeof val === "string") return SECRET_VALUE_RE.test(val);
  if (Array.isArray(val)) {
    for (let i = 0; i < val.length; i++) {
      if (hasSecretPattern(val[i])) return true;
    }
    return false;
  }
  if (val && typeof val === "object") {
    const keys = Object.keys(val);
    for (let i = 0; i < keys.length; i++) {
      if (hasSecretPattern(val[keys[i]])) return true;
    }
  }
  return false;
}

module.exports = {
  serverVersion,
  ALPHABET,
  randomCode,
  sha256hex,
  utf8ByteLength,
  sliceUTF8,
  truncateJSON,
  hasSecretPattern,
  resolveNodeFromToken,
  nodeOrDeny,
  ownerOrDeny,
  isLocalNoMFA,
  writeAudit,
  actorLabel,
  extractNodeTelemetry,
  applyNodeTelemetry,
  isValidWebhookURL,
  sendWebhook,
  dispatchWebhooks,
};
