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

function nodeOrDeny(e) {
  if (!e || !e.auth) {
    throw new UnauthorizedError("node authentication required", {});
  }
  if (e.auth.collection().name !== "nodes") {
    throw new UnauthorizedError("node authentication required", {});
  }
  if (e.auth.getBool("revoked")) {
    throw new UnauthorizedError("node revoked", {});
  }
  return e.auth;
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

module.exports = {
  ALPHABET,
  randomCode,
  sha256hex,
  truncateJSON,
  nodeOrDeny,
  ownerOrDeny,
};
