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

module.exports = {
  ALPHABET,
  randomCode,
  sha256hex,
  truncateJSON,
  resolveNodeFromToken,
  nodeOrDeny,
  ownerOrDeny,
  isLocalNoMFA,
};
