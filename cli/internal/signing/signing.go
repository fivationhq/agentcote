package signing

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// VersionV1 is the current control-message signature protocol version.
	VersionV1 = "v1"
	// MaxClockSkewSec allows up to 5 minutes of forward clock skew on sig_at.
	MaxClockSkewSec = 300
	// DefaultTTL is the default signature lifetime (24 hours, matching hub message expiry).
	DefaultTTL = 24 * time.Hour
	// BackupIterations is the PBKDF2-SHA256 iteration count for zero-knowledge key backups.
	BackupIterations = 210000
)

// Envelope carries the signed control message fields verified locally by the CLI.
type Envelope struct {
	SessionID  string `json:"session_id"`
	Kind       string `json:"kind"`
	Body       string `json:"body"`
	Choice     string `json:"choice"`
	SigVersion string `json:"sig_version,omitempty"`
	SigKeyID   string `json:"sig_key_id,omitempty"`
	SigNonce   string `json:"sig_nonce,omitempty"`
	SigAt      int64  `json:"sig_at,omitempty"`
	SigExpires int64  `json:"sig_expires,omitempty"`
	Signature  string `json:"signature,omitempty"`
}

// EncryptedBackup is the zero-knowledge PBKDF2-SHA256 + AES-256-GCM JSON envelope
// wrapping a 32-byte Ed25519 seed.
type EncryptedBackup struct {
	V    int    `json:"v"`
	KDF  string `json:"kdf"`
	Iter int    `json:"iter"`
	Salt string `json:"salt"`
	IV   string `json:"iv"`
	CT   string `json:"ct"`
}

// KeyID returns the 16-char uppercase hex fingerprint (first 8 bytes of SHA-256(pubKey)).
func KeyID(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return strings.ToUpper(hex.EncodeToString(sum[:8]))
}

// FormatKeyID formats a 16-char hex KeyID as XXXX-XXXX-XXXX-XXXX.
func FormatKeyID(id string) string {
	clean := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(id), "-", ""))
	if len(clean) != 16 {
		return clean
	}
	return clean[0:4] + "-" + clean[4:8] + "-" + clean[8:12] + "-" + clean[12:16]
}

// DecodePublicKey decodes a raw 32-byte base64url (unpadded) Ed25519 public key.
func DecodePublicKey(b64url string) (ed25519.PublicKey, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(b64url))
	if err != nil {
		return nil, fmt.Errorf("decode public key: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("invalid public key length %d (expected %d)", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}

// DecodeSeed decodes a raw 32-byte base64url (unpadded) Ed25519 seed into a PrivateKey.
func DecodeSeed(b64url string) (ed25519.PrivateKey, error) {
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(b64url))
	if err != nil {
		return nil, fmt.Errorf("decode seed: %w", err)
	}
	if len(raw) != ed25519.SeedSize {
		return nil, fmt.Errorf("invalid seed length %d (expected %d)", len(raw), ed25519.SeedSize)
	}
	return ed25519.NewKeyFromSeed(raw), nil
}

// CanonicalBytes builds the exact 8-line UTF-8 signing payload shared with dashboard/crypto.js.
func CanonicalBytes(sessionID, kind, body, choice, nonce string, at, expires int64) []byte {
	bodySum := sha256.Sum256([]byte(body))
	choiceSum := sha256.Sum256([]byte(choice))
	s := fmt.Sprintf(
		"cote-sig-v1\nsession:%s\nkind:%s\nbody_sha256:%s\nchoice_sha256:%s\nnonce:%s\nat:%d\nexpires:%d",
		sessionID,
		kind,
		hex.EncodeToString(bodySum[:]),
		hex.EncodeToString(choiceSum[:]),
		nonce,
		at,
		expires,
	)
	return []byte(s)
}

// SignControlWithNonce signs a control message using a caller-provided nonce and timestamps.
func SignControlWithNonce(priv ed25519.PrivateKey, sessionID, kind, body, choice, nonce string, at, expires int64) Envelope {
	pub := priv.Public().(ed25519.PublicKey)
	canonical := CanonicalBytes(sessionID, kind, body, choice, nonce, at, expires)
	sig := ed25519.Sign(priv, canonical)
	return Envelope{
		SessionID:  sessionID,
		Kind:       kind,
		Body:       body,
		Choice:     choice,
		SigVersion: VersionV1,
		SigKeyID:   KeyID(pub),
		SigNonce:   nonce,
		SigAt:      at,
		SigExpires: expires,
		Signature:  base64.RawURLEncoding.EncodeToString(sig),
	}
}

// SignControl signs a control message with a fresh 16-byte random hex nonce.
func SignControl(priv ed25519.PrivateKey, sessionID, kind, body, choice string, now time.Time, ttl time.Duration) (Envelope, error) {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return Envelope{}, fmt.Errorf("generate nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes)
	at := now.UTC().Unix()
	expires := now.UTC().Add(ttl).Unix()
	return SignControlWithNonce(priv, sessionID, kind, body, choice, nonce, at, expires), nil
}

// VerifyControl verifies an Ed25519 control signature against the pinned public key,
// key ID, clock skew bounds, and expiration timestamp.
func VerifyControl(pubKeyB64URL, pinnedKeyID string, env Envelope, now time.Time) error {
	if strings.TrimSpace(env.SigVersion) != VersionV1 {
		return fmt.Errorf("unsupported or missing sig_version %q", env.SigVersion)
	}
	if strings.TrimSpace(env.SigNonce) == "" {
		return errors.New("missing sig_nonce")
	}
	if strings.TrimSpace(env.Signature) == "" {
		return errors.New("missing signature")
	}

	pub, err := DecodePublicKey(pubKeyB64URL)
	if err != nil {
		return fmt.Errorf("pinned public key invalid: %w", err)
	}
	expectedID := KeyID(pub)
	if pinnedKeyID != "" && !strings.EqualFold(strings.TrimSpace(pinnedKeyID), expectedID) {
		return fmt.Errorf("pinned key_id mismatch: config=%s computed=%s", pinnedKeyID, expectedID)
	}
	if !strings.EqualFold(strings.TrimSpace(env.SigKeyID), expectedID) {
		return fmt.Errorf("signature key_id %q does not match pinned key %s", env.SigKeyID, expectedID)
	}

	nowSec := now.UTC().Unix()
	if env.SigAt <= 0 || env.SigExpires <= env.SigAt {
		return errors.New("invalid signature timestamps")
	}
	if env.SigAt > nowSec+MaxClockSkewSec {
		return fmt.Errorf("signature timestamp %d is too far in the future", env.SigAt)
	}
	if nowSec > env.SigExpires {
		return fmt.Errorf("signature expired at %d (now %d)", env.SigExpires, nowSec)
	}

	sigBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(env.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("malformed ed25519 signature")
	}

	canonical := CanonicalBytes(env.SessionID, env.Kind, env.Body, env.Choice, env.SigNonce, env.SigAt, env.SigExpires)
	if !ed25519.Verify(pub, canonical, sigBytes) {
		return errors.New("ed25519 signature verification failed")
	}
	return nil
}

// EncryptBackup encrypts a 32-byte Ed25519 seed with PBKDF2-SHA256 + AES-256-GCM.
func EncryptBackup(seed []byte, passphrase string) (string, error) {
	if len(seed) != ed25519.SeedSize {
		return "", fmt.Errorf("invalid seed length %d", len(seed))
	}
	if len(passphrase) < 8 {
		return "", errors.New("passphrase must be at least 8 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	iv := make([]byte, 12)
	if _, err := rand.Read(iv); err != nil {
		return "", err
	}
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, BackupIterations, 32)
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	ct := gcm.Seal(nil, iv, seed, nil)
	out := EncryptedBackup{
		V:    1,
		KDF:  "PBKDF2-SHA256",
		Iter: BackupIterations,
		Salt: base64.RawURLEncoding.EncodeToString(salt),
		IV:   base64.RawURLEncoding.EncodeToString(iv),
		CT:   base64.RawURLEncoding.EncodeToString(ct),
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// DecryptBackup decrypts a zero-knowledge PBKDF2-SHA256 + AES-256-GCM backup JSON
// into an Ed25519 PrivateKey.
func DecryptBackup(backupJSON, passphrase string) (ed25519.PrivateKey, error) {
	var b EncryptedBackup
	if err := json.Unmarshal([]byte(strings.TrimSpace(backupJSON)), &b); err != nil {
		return nil, fmt.Errorf("parse encrypted backup: %w", err)
	}
	if b.V != 1 || b.KDF != "PBKDF2-SHA256" || b.Iter < 10000 || b.Iter > 2000000 {
		return nil, errors.New("unsupported encrypted backup parameters")
	}
	salt, err := base64.RawURLEncoding.DecodeString(b.Salt)
	if err != nil || len(salt) < 8 {
		return nil, errors.New("invalid backup salt")
	}
	iv, err := base64.RawURLEncoding.DecodeString(b.IV)
	if err != nil || len(iv) != 12 {
		return nil, errors.New("invalid backup iv")
	}
	ct, err := base64.RawURLEncoding.DecodeString(b.CT)
	if err != nil || len(ct) < 16 {
		return nil, errors.New("invalid backup ciphertext")
	}
	key, err := pbkdf2.Key(sha256.New, passphrase, salt, b.Iter, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	seed, err := gcm.Open(nil, iv, ct, nil)
	if err != nil {
		return nil, errors.New("incorrect passphrase or corrupted backup")
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("decrypted seed has unexpected length %d", len(seed))
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

const (
	// RoomSigVersion is the domain-separated signature version for room action approvals.
	RoomSigVersion = "cote-room-sig-v1"
)

// RoomApprovalEnvelope carries a domain-separated Ed25519 owner approval signature
// for a published room action/handoff/review card.
type RoomApprovalEnvelope struct {
	RoomID     string `json:"room_id"`
	MessageID  string `json:"message_id"`
	Seq        int    `json:"seq"`
	Purpose    string `json:"purpose"`
	Body       string `json:"body"`
	SigVersion string `json:"sig_version"`
	SigKeyID   string `json:"sig_key_id"`
	SigNonce   string `json:"sig_nonce"`
	SigAt      int64  `json:"sig_at"`
	SigExpires int64  `json:"sig_expires"`
	Signature  string `json:"signature"`
}

// CanonicalRoomApprovalBytes builds the exact 9-line UTF-8 signing payload shared with dashboard/crypto.js.
func CanonicalRoomApprovalBytes(roomID, messageID string, seq int, purpose, body, nonce string, at, expires int64) []byte {
	bodySum := sha256.Sum256([]byte(body))
	s := fmt.Sprintf(
		"cote-room-sig-v1\nroom:%s\nmessage:%s\nseq:%d\npurpose:%s\nbody_sha256:%s\nnonce:%s\nat:%d\nexpires:%d",
		roomID,
		messageID,
		seq,
		purpose,
		hex.EncodeToString(bodySum[:]),
		nonce,
		at,
		expires,
	)
	return []byte(s)
}

// SignRoomApprovalWithNonce signs a room approval envelope using a caller-provided nonce and timestamps.
func SignRoomApprovalWithNonce(priv ed25519.PrivateKey, roomID, messageID string, seq int, purpose, body, nonce string, at, expires int64) RoomApprovalEnvelope {
	pub := priv.Public().(ed25519.PublicKey)
	canonical := CanonicalRoomApprovalBytes(roomID, messageID, seq, purpose, body, nonce, at, expires)
	sig := ed25519.Sign(priv, canonical)
	return RoomApprovalEnvelope{
		RoomID:     roomID,
		MessageID:  messageID,
		Seq:        seq,
		Purpose:    purpose,
		Body:       body,
		SigVersion: RoomSigVersion,
		SigKeyID:   KeyID(pub),
		SigNonce:   nonce,
		SigAt:      at,
		SigExpires: expires,
		Signature:  base64.RawURLEncoding.EncodeToString(sig),
	}
}

// SignRoomApproval signs a room approval envelope with a fresh 16-byte random hex nonce.
func SignRoomApproval(priv ed25519.PrivateKey, roomID, messageID string, seq int, purpose, body string, now time.Time, ttl time.Duration) (RoomApprovalEnvelope, error) {
	if ttl <= 0 {
		ttl = DefaultTTL
	}
	nonceBytes := make([]byte, 16)
	if _, err := rand.Read(nonceBytes); err != nil {
		return RoomApprovalEnvelope{}, fmt.Errorf("generate nonce: %w", err)
	}
	nonce := hex.EncodeToString(nonceBytes)
	at := now.UTC().Unix()
	expires := now.UTC().Add(ttl).Unix()
	return SignRoomApprovalWithNonce(priv, roomID, messageID, seq, purpose, body, nonce, at, expires), nil
}

// VerifyRoomApproval verifies a domain-separated cote-room-sig-v1 Ed25519 approval signature.
func VerifyRoomApproval(pubKeyB64URL, pinnedKeyID string, env RoomApprovalEnvelope, now time.Time) error {
	if strings.TrimSpace(env.SigVersion) != RoomSigVersion {
		return fmt.Errorf("unsupported or missing sig_version %q", env.SigVersion)
	}
	if strings.TrimSpace(env.SigNonce) == "" {
		return errors.New("missing sig_nonce")
	}
	if strings.TrimSpace(env.Signature) == "" {
		return errors.New("missing signature")
	}
	pub, err := DecodePublicKey(pubKeyB64URL)
	if err != nil {
		return fmt.Errorf("pinned public key invalid: %w", err)
	}
	expectedID := KeyID(pub)
	if pinnedKeyID != "" && !strings.EqualFold(strings.TrimSpace(pinnedKeyID), expectedID) {
		return fmt.Errorf("pinned key_id mismatch: config=%s computed=%s", pinnedKeyID, expectedID)
	}
	if !strings.EqualFold(strings.TrimSpace(env.SigKeyID), expectedID) {
		return fmt.Errorf("signature key_id %q does not match pinned key %s", env.SigKeyID, expectedID)
	}
	nowSec := now.UTC().Unix()
	if env.SigAt <= 0 || env.SigExpires <= env.SigAt {
		return errors.New("invalid signature timestamps")
	}
	if env.SigAt > nowSec+MaxClockSkewSec {
		return fmt.Errorf("signature timestamp %d is too far in the future", env.SigAt)
	}
	if nowSec > env.SigExpires {
		return fmt.Errorf("signature expired at %d (now %d)", env.SigExpires, nowSec)
	}
	sigBytes, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(env.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("malformed ed25519 signature")
	}
	canonical := CanonicalRoomApprovalBytes(env.RoomID, env.MessageID, env.Seq, env.Purpose, env.Body, env.SigNonce, env.SigAt, env.SigExpires)
	if !ed25519.Verify(pub, canonical, sigBytes) {
		return errors.New("ed25519 room approval signature verification failed")
	}
	return nil
}
