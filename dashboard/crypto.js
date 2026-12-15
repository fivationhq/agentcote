// Zero-dependency WebCrypto Ed25519 + PBKDF2-SHA256 + AES-256-GCM control signing
// Byte-identical canonical format with cli/internal/signing/signing.go (`cote-sig-v1`).

const PKCS8_ED25519_PREFIX = new Uint8Array([
  0x30, 0x2e, 0x02, 0x01, 0x00, 0x30, 0x05, 0x06,
  0x03, 0x2b, 0x65, 0x70, 0x04, 0x22, 0x04, 0x20,
]);

const IDB_NAME = 'agentcote-crypto';
const IDB_STORE = 'keys';
const IDB_KEY_ID = 'owner-ed25519';
const BACKUP_ITERATIONS = 210000;

export function bytesToBase64Url(bytes) {
  const arr = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
  let bin = '';
  for (let i = 0; i < arr.length; i += 1) {
    bin += String.fromCharCode(arr[i]);
  }
  return btoa(bin).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/g, '');
}

export function base64UrlToBytes(str) {
  const clean = String(str || '').trim().replace(/-/g, '+').replace(/_/g, '/');
  const pad = clean.length % 4 === 0 ? '' : '='.repeat(4 - (clean.length % 4));
  const bin = atob(clean + pad);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i += 1) {
    out[i] = bin.charCodeAt(i);
  }
  return out;
}

export function bytesToHex(bytes) {
  const arr = bytes instanceof Uint8Array ? bytes : new Uint8Array(bytes);
  let out = '';
  for (let i = 0; i < arr.length; i += 1) {
    out += arr[i].toString(16).padStart(2, '0');
  }
  return out;
}

export function hexToBytes(hexStr) {
  const clean = String(hexStr || '').trim();
  const out = new Uint8Array(clean.length / 2);
  for (let i = 0; i < out.length; i += 1) {
    out[i] = parseInt(clean.slice(i * 2, i * 2 + 2), 16);
  }
  return out;
}

export function formatKeyId(id) {
  const clean = String(id || '').replace(/[^a-fA-F0-9]/g, '').toUpperCase();
  if (clean.length !== 16) return clean;
  return `${clean.slice(0, 4)}-${clean.slice(4, 8)}-${clean.slice(8, 12)}-${clean.slice(12, 16)}`;
}

async function sha256Bytes(data) {
  const buf = data instanceof Uint8Array ? data : new TextEncoder().encode(String(data || ''));
  const digest = await globalThis.crypto.subtle.digest('SHA-256', buf);
  return new Uint8Array(digest);
}

export async function computeKeyId(rawPubBytes) {
  const sum = await sha256Bytes(rawPubBytes);
  return bytesToHex(sum.slice(0, 8)).toUpperCase();
}

export async function isEd25519Supported() {
  try {
    if (!globalThis.crypto || !globalThis.crypto.subtle) return false;
    await globalThis.crypto.subtle.generateKey({ name: 'Ed25519' }, true, ['sign', 'verify']);
    return true;
  } catch (_) {
    return false;
  }
}

function buildPkcs8FromSeed(seed32) {
  const seed = seed32 instanceof Uint8Array ? seed32 : new Uint8Array(seed32);
  if (seed.length !== 32) {
    throw new Error(`Invalid Ed25519 seed length: ${seed.length}`);
  }
  const pkcs8 = new Uint8Array(48);
  pkcs8.set(PKCS8_ED25519_PREFIX, 0);
  pkcs8.set(seed, 16);
  return pkcs8;
}

export async function importSeedKeyPair(seed32) {
  const seed = seed32 instanceof Uint8Array ? seed32 : new Uint8Array(seed32);
  const pkcs8 = buildPkcs8FromSeed(seed);
  const privateKey = await globalThis.crypto.subtle.importKey(
    'pkcs8',
    pkcs8,
    { name: 'Ed25519' },
    true,
    ['sign']
  );
  // Derive public key via JWK export (supported in Chrome/Safari/Firefox/Node WebCrypto).
  const jwk = await globalThis.crypto.subtle.exportKey('jwk', privateKey);
  if (!jwk || !jwk.x) {
    throw new Error('Unable to derive Ed25519 public key from seed');
  }
  const rawPub = base64UrlToBytes(jwk.x);
  const publicKey = await globalThis.crypto.subtle.importKey(
    'raw',
    rawPub,
    { name: 'Ed25519' },
    true,
    ['verify']
  );
  const keyId = await computeKeyId(rawPub);
  return {
    seed: new Uint8Array(seed),
    seedB64: bytesToBase64Url(seed),
    publicKeyBytes: rawPub,
    publicKeyB64: bytesToBase64Url(rawPub),
    keyId,
    formattedKeyId: formatKeyId(keyId),
    privateKey,
    publicKey,
  };
}

export async function generateSigningKeyPair() {
  const seed = new Uint8Array(32);
  globalThis.crypto.getRandomValues(seed);
  return importSeedKeyPair(seed);
}

export async function canonicalControlString({
  session_id = '',
  kind = '',
  body = '',
  choice = '',
  sig_nonce = '',
  sig_at = 0,
  sig_expires = 0,
}) {
  const bodyHex = bytesToHex(await sha256Bytes(String(body || '')));
  const choiceHex = bytesToHex(await sha256Bytes(String(choice || '')));
  return [
    'cote-sig-v1',
    `session:${String(session_id || '')}`,
    `kind:${String(kind || '')}`,
    `body_sha256:${bodyHex}`,
    `choice_sha256:${choiceHex}`,
    `nonce:${String(sig_nonce || '')}`,
    `at:${Math.floor(Number(sig_at) || 0)}`,
    `expires:${Math.floor(Number(sig_expires) || 0)}`,
  ].join('\n');
}

export async function signControlMessage(
  seedOrRecord,
  { session_id, kind, body = '', choice = '', nowSec, ttlSec = 24 * 3600, nonce }
) {
  const seed =
    seedOrRecord instanceof Uint8Array
      ? seedOrRecord
      : seedOrRecord && seedOrRecord.seed instanceof Uint8Array
        ? seedOrRecord.seed
        : base64UrlToBytes(seedOrRecord && seedOrRecord.seedB64 ? seedOrRecord.seedB64 : seedOrRecord);
  const kp = await importSeedKeyPair(seed);

  let sigNonce = String(nonce || '').trim();
  if (!sigNonce) {
    const nb = new Uint8Array(16);
    globalThis.crypto.getRandomValues(nb);
    sigNonce = bytesToHex(nb);
  }
  const sigAt = nowSec !== undefined ? Math.floor(Number(nowSec)) : Math.floor(Date.now() / 1000);
  const sigExpires = sigAt + Math.floor(Number(ttlSec) || 24 * 3600);

  const canonical = await canonicalControlString({
    session_id,
    kind,
    body,
    choice,
    sig_nonce: sigNonce,
    sig_at: sigAt,
    sig_expires: sigExpires,
  });
  const sigBuf = await globalThis.crypto.subtle.sign(
    { name: 'Ed25519' },
    kp.privateKey,
    new TextEncoder().encode(canonical)
  );
  return {
    sig_version: 'v1',
    sig_key_id: kp.keyId,
    sig_nonce: sigNonce,
    sig_at: sigAt,
    sig_expires: sigExpires,
    signature: bytesToBase64Url(new Uint8Array(sigBuf)),
  };
}

export async function verifyControlMessage(publicKeyB64, pinnedKeyId, env, nowSec) {
  if (!env || env.sig_version !== 'v1' || !env.signature || !env.sig_nonce) {
    return false;
  }
  const rawPub = base64UrlToBytes(publicKeyB64);
  if (rawPub.length !== 32) return false;
  const computedId = await computeKeyId(rawPub);
  if (pinnedKeyId && computedId !== String(pinnedKeyId).toUpperCase()) return false;
  if (String(env.sig_key_id || '').toUpperCase() !== computedId) return false;

  const now = nowSec !== undefined ? Math.floor(Number(nowSec)) : Math.floor(Date.now() / 1000);
  if (!env.sig_at || !env.sig_expires || env.sig_expires <= env.sig_at) return false;
  if (env.sig_at > now + 300 || now > env.sig_expires) return false;

  const sigBytes = base64UrlToBytes(env.signature);
  if (sigBytes.length !== 64) return false;

  const pubKey = await globalThis.crypto.subtle.importKey(
    'raw',
    rawPub,
    { name: 'Ed25519' },
    false,
    ['verify']
  );
  const canonical = await canonicalControlString(env);
  return globalThis.crypto.subtle.verify(
    { name: 'Ed25519' },
    pubKey,
    sigBytes,
    new TextEncoder().encode(canonical)
  );
}

async function deriveAesKey(passphrase, salt, iterations) {
  const baseKey = await globalThis.crypto.subtle.importKey(
    'raw',
    new TextEncoder().encode(String(passphrase || '')),
    { name: 'PBKDF2' },
    false,
    ['deriveKey']
  );
  return globalThis.crypto.subtle.deriveKey(
    { name: 'PBKDF2', salt, iterations, hash: 'SHA-256' },
    baseKey,
    { name: 'AES-GCM', length: 256 },
    false,
    ['encrypt', 'decrypt']
  );
}

export async function encryptSigningBackup(seed32, passphrase) {
  const seed = seed32 instanceof Uint8Array ? seed32 : new Uint8Array(seed32);
  if (seed.length !== 32) throw new Error('Invalid seed length');
  if (String(passphrase || '').length < 8) {
    throw new Error('Passphrase must be at least 8 characters');
  }
  const salt = new Uint8Array(16);
  const iv = new Uint8Array(12);
  globalThis.crypto.getRandomValues(salt);
  globalThis.crypto.getRandomValues(iv);

  const aesKey = await deriveAesKey(passphrase, salt, BACKUP_ITERATIONS);
  const ctBuf = await globalThis.crypto.subtle.encrypt({ name: 'AES-GCM', iv }, aesKey, seed);
  return JSON.stringify({
    v: 1,
    kdf: 'PBKDF2-SHA256',
    iter: BACKUP_ITERATIONS,
    salt: bytesToBase64Url(salt),
    iv: bytesToBase64Url(iv),
    ct: bytesToBase64Url(new Uint8Array(ctBuf)),
  });
}

export async function decryptSigningBackup(backupJson, passphrase) {
  let parsed;
  try {
    parsed = JSON.parse(String(backupJson || ''));
  } catch (_) {
    throw new Error('Invalid encrypted backup format');
  }
  if (!parsed || parsed.v !== 1 || parsed.kdf !== 'PBKDF2-SHA256') {
    throw new Error('Unsupported encrypted backup format');
  }
  const salt = base64UrlToBytes(parsed.salt);
  const iv = base64UrlToBytes(parsed.iv);
  const ct = base64UrlToBytes(parsed.ct);
  const iter = Number(parsed.iter) || BACKUP_ITERATIONS;
  const aesKey = await deriveAesKey(passphrase, salt, iter);
  try {
    const plain = await globalThis.crypto.subtle.decrypt({ name: 'AES-GCM', iv }, aesKey, ct);
    const seed = new Uint8Array(plain);
    if (seed.length !== 32) throw new Error('Invalid decrypted seed length');
    return importSeedKeyPair(seed);
  } catch (_) {
    throw new Error('Incorrect passphrase or corrupted backup');
  }
}

function openCryptoDB() {
  return new Promise((resolve, reject) => {
    if (typeof indexedDB === 'undefined') {
      resolve(null);
      return;
    }
    const req = indexedDB.open(IDB_NAME, 1);
    req.onupgradeneeded = () => {
      const db = req.result;
      if (!db.objectStoreNames.contains(IDB_STORE)) {
        db.createObjectStore(IDB_STORE);
      }
    };
    req.onsuccess = () => resolve(req.result);
    req.onerror = () => reject(req.error);
  });
}

export async function saveLocalSigningKey({ seedB64, publicKeyB64, keyId }) {
  const db = await openCryptoDB().catch(() => null);
  if (!db) return false;
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(IDB_STORE, 'readwrite');
      tx.objectStore(IDB_STORE).put(
        { seedB64: String(seedB64), publicKeyB64: String(publicKeyB64), keyId: String(keyId) },
        IDB_KEY_ID
      );
      tx.oncomplete = () => {
        db.close();
        resolve(true);
      };
      tx.onerror = () => {
        db.close();
        resolve(false);
      };
    } catch (_) {
      db.close();
      resolve(false);
    }
  });
}

export async function loadLocalSigningKey() {
  const db = await openCryptoDB().catch(() => null);
  if (!db) return null;
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(IDB_STORE, 'readonly');
      const req = tx.objectStore(IDB_STORE).get(IDB_KEY_ID);
      req.onsuccess = () => {
        const val = req.result || null;
        db.close();
        resolve(val);
      };
      req.onerror = () => {
        db.close();
        resolve(null);
      };
    } catch (_) {
      db.close();
      resolve(null);
    }
  });
}

export async function clearLocalSigningKey() {
  const db = await openCryptoDB().catch(() => null);
  if (!db) return false;
  return new Promise((resolve) => {
    try {
      const tx = db.transaction(IDB_STORE, 'readwrite');
      tx.objectStore(IDB_STORE).delete(IDB_KEY_ID);
      tx.oncomplete = () => {
        db.close();
        resolve(true);
      };
      tx.onerror = () => {
        db.close();
        resolve(false);
      };
    } catch (_) {
      db.close();
      resolve(false);
    }
  });
}

export async function canonicalRoomApprovalString({
  room_id = '',
  message_id = '',
  seq = 0,
  purpose = 'action-approve',
  body = '',
  sig_nonce = '',
  sig_at = 0,
  sig_expires = 0,
}) {
  const bodyHex = bytesToHex(await sha256Bytes(String(body || '')));
  return [
    'cote-room-sig-v1',
    `room:${String(room_id || '')}`,
    `message:${String(message_id || '')}`,
    `seq:${Math.floor(Number(seq) || 0)}`,
    `purpose:${String(purpose || 'action-approve')}`,
    `body_sha256:${bodyHex}`,
    `nonce:${String(sig_nonce || '')}`,
    `at:${Math.floor(Number(sig_at) || 0)}`,
    `expires:${Math.floor(Number(sig_expires) || 0)}`,
  ].join('\n');
}

export async function signRoomApproval(
  seedOrRecord,
  { room_id, message_id, seq = 0, purpose = 'action-approve', body = '', nowSec, ttlSec = 24 * 3600, nonce }
) {
  const seed =
    seedOrRecord instanceof Uint8Array
      ? seedOrRecord
      : seedOrRecord && seedOrRecord.seed instanceof Uint8Array
        ? seedOrRecord.seed
        : base64UrlToBytes(seedOrRecord && seedOrRecord.seedB64 ? seedOrRecord.seedB64 : seedOrRecord);
  const kp = await importSeedKeyPair(seed);

  let sigNonce = String(nonce || '').trim();
  if (!sigNonce) {
    const nb = new Uint8Array(16);
    globalThis.crypto.getRandomValues(nb);
    sigNonce = bytesToHex(nb);
  }
  const sigAt = nowSec !== undefined ? Math.floor(Number(nowSec)) : Math.floor(Date.now() / 1000);
  const sigExpires = sigAt + Math.floor(Number(ttlSec) || 24 * 3600);

  const canonical = await canonicalRoomApprovalString({
    room_id,
    message_id,
    seq,
    purpose,
    body,
    sig_nonce: sigNonce,
    sig_at: sigAt,
    sig_expires: sigExpires,
  });
  const sigBuf = await globalThis.crypto.subtle.sign(
    { name: 'Ed25519' },
    kp.privateKey,
    new TextEncoder().encode(canonical)
  );
  return {
    sig_version: 'cote-room-sig-v1',
    sig_key_id: kp.keyId,
    sig_nonce: sigNonce,
    sig_at: sigAt,
    sig_expires: sigExpires,
    signature: bytesToBase64Url(new Uint8Array(sigBuf)),
  };
}

export async function verifyRoomApproval(publicKeyB64, pinnedKeyId, env, nowSec) {
  if (!env || env.sig_version !== 'cote-room-sig-v1' || !env.signature || !env.sig_nonce) {
    return false;
  }
  const rawPub = base64UrlToBytes(publicKeyB64);
  if (rawPub.length !== 32) return false;
  const computedId = await computeKeyId(rawPub);
  if (pinnedKeyId && computedId !== String(pinnedKeyId).toUpperCase()) return false;
  if (String(env.sig_key_id || '').toUpperCase() !== computedId) return false;

  const now = nowSec !== undefined ? Math.floor(Number(nowSec)) : Math.floor(Date.now() / 1000);
  if (!env.sig_at || !env.sig_expires || env.sig_expires <= env.sig_at) return false;
  if (env.sig_at > now + 300 || now > env.sig_expires) return false;

  const sigBytes = base64UrlToBytes(env.signature);
  if (sigBytes.length !== 64) return false;

  const pubKey = await globalThis.crypto.subtle.importKey(
    'raw',
    rawPub,
    { name: 'Ed25519' },
    false,
    ['verify']
  );
  const canonical = await canonicalRoomApprovalString(env);
  return globalThis.crypto.subtle.verify(
    { name: 'Ed25519' },
    pubKey,
    sigBytes,
    new TextEncoder().encode(canonical)
  );
}
