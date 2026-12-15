package signing

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"testing"
	"time"
)

func TestKnownAnswerVectorMatchesJSWebCrypto(t *testing.T) {
	// Deterministic 32-byte seed: 01 02 03 ... 20 (hex)
	seedHex := "0102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f20"
	seed, err := hex.DecodeString(seedHex)
	if err != nil {
		t.Fatalf("decode seed: %v", err)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	pubB64 := base64.RawURLEncoding.EncodeToString(pub)
	kid := KeyID(pub)

	env := SignControlWithNonce(
		priv,
		"sess-vector-1",
		"instruct",
		"Run unit tests\nwith coverage",
		"",
		"00112233445566778899aabbccddeeff",
		1700000000,
		1700086400,
	)

	now := time.Unix(1700000100, 0).UTC()
	if err := VerifyControl(pubB64, kid, env, now); err != nil {
		t.Fatalf("VerifyControl failed: %v", err)
	}
	t.Logf("VECTOR pub=%s key_id=%s sig=%s", pubB64, kid, env.Signature)

	// Tampered body MUST fail
	badBody := env
	badBody.Body = "Run rm -rf /"
	if err := VerifyControl(pubB64, kid, badBody, now); err == nil {
		t.Fatal("expected tampered body to fail verification")
	}

	// Tampered session_id MUST fail
	badSess := env
	badSess.SessionID = "sess-other"
	if err := VerifyControl(pubB64, kid, badSess, now); err == nil {
		t.Fatal("expected tampered session_id to fail verification")
	}

	// Expired signature MUST fail
	if err := VerifyControl(pubB64, kid, env, time.Unix(1700086401, 0).UTC()); err == nil {
		t.Fatal("expected expired signature to fail verification")
	}

	// Too far in future MUST fail
	if err := VerifyControl(pubB64, kid, env, time.Unix(1699999000, 0).UTC()); err == nil {
		t.Fatal("expected future-skewed signature to fail verification")
	}

	// Wrong key_id MUST fail
	if err := VerifyControl(pubB64, "FFFFFFFFFFFFFFFF", env, now); err == nil {
		t.Fatal("expected mismatched pinned key_id to fail verification")
	}
}

func TestEncryptDecryptBackupRoundTrip(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(255 - i)
	}
	backup, err := EncryptBackup(seed, "my-strong-passphrase")
	if err != nil {
		t.Fatalf("EncryptBackup: %v", err)
	}
	priv, err := DecryptBackup(backup, "my-strong-passphrase")
	if err != nil {
		t.Fatalf("DecryptBackup: %v", err)
	}
	if string(priv.Seed()) != string(seed) {
		t.Fatal("decrypted seed mismatch")
	}
	if _, err := DecryptBackup(backup, "wrong-passphrase"); err == nil {
		t.Fatal("expected wrong passphrase to fail decryption")
	}
}

func TestRoomApprovalSignatureAndCrossProtocolIsolation(t *testing.T) {
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	pubB64 := base64.RawURLEncoding.EncodeToString(pub)
	keyID := KeyID(pub)

	env := SignRoomApprovalWithNonce(
		priv,
		"room-1",
		"msg-9",
		4,
		"action-approve",
		"Run integration tests",
		"0123456789abcdef0123456789abcdef",
		1700000000,
		1700086400,
	)

	now := time.Unix(1700000100, 0).UTC()
	if err := VerifyRoomApproval(pubB64, keyID, env, now); err != nil {
		t.Fatalf("VerifyRoomApproval failed: %v", err)
	}

	// Cross-protocol replay: room signature MUST NOT verify as a control message.
	asCtrl := Envelope{
		SessionID:  env.RoomID,
		Kind:       "answer",
		Body:       env.Body,
		SigVersion: VersionV1,
		SigKeyID:   env.SigKeyID,
		SigNonce:   env.SigNonce,
		SigAt:      env.SigAt,
		SigExpires: env.SigExpires,
		Signature:  env.Signature,
	}
	if err := VerifyControl(pubB64, keyID, asCtrl, now); err == nil {
		t.Fatalf("expected cross-protocol replay of room signature into VerifyControl to fail")
	}

	// Control signature MUST NOT verify as a room approval.
	ctrlEnv := SignControlWithNonce(priv, "room-1", "answer", env.Body, "", env.SigNonce, env.SigAt, env.SigExpires)
	asRoom := env
	asRoom.Signature = ctrlEnv.Signature
	if err := VerifyRoomApproval(pubB64, keyID, asRoom, now); err == nil {
		t.Fatalf("expected cross-protocol replay of control signature into VerifyRoomApproval to fail")
	}

	// Print/pin deterministic signature so dashboard/board.test.js can assert byte-for-byte parity.
	t.Logf("room-sig-v1 vector sig=%s", env.Signature)
}
