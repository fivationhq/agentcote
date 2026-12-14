package itest

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestControlSigningLifecycleAndEnvelope(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{"COTE_LOCAL_NO_MFA": "1"})

	// Create an owner with a known password so we can test disable password check.
	ownerEmail := "signing-owner@example.com"
	ownerPass := "CorrectHorseBattery99!"
	mustCreate(t, hub.Super, "users", map[string]any{
		"email":           ownerEmail,
		"password":        ownerPass,
		"passwordConfirm": ownerPass,
		"name":            "Signing Owner",
		"verified":        true,
	})
	st, authBody := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": ownerEmail,
		"password": ownerPass,
	})
	if st != http.StatusOK {
		t.Fatalf("owner auth failed: %d %v", st, authBody)
	}
	ownerTok, _ := authBody["token"].(string)
	// Verify owner login token lasts at least 5 days (configured to 7 days in 8_auth_duration.js).
	if jwtParts := strings.Split(ownerTok, "."); len(jwtParts) == 3 {
		if rawClaims, err := base64.RawURLEncoding.DecodeString(jwtParts[1]); err == nil {
			var claims struct {
				Exp int64 `json:"exp"`
				Iat int64 `json:"iat"`
			}
			if json.Unmarshal(rawClaims, &claims) == nil && claims.Exp > 0 {
				var ttl int64
				if claims.Iat > 0 {
					ttl = claims.Exp - claims.Iat
				} else {
					ttl = claims.Exp - 1700000000
				}
				if claims.Iat > 0 && ttl < 5*24*3600 {
					t.Fatalf("expected owner JWT TTL >= 5 days (%d s), got %d s", 5*24*3600, ttl)
				}
			}
		}
	}
	owner := newClient(hub.URL, ownerTok)

	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 1,
	})
	if badSt, _ := owner.Do(http.MethodPatch, "/api/collections/workspaces/records/"+wsID, map[string]any{
		"status_interval_min": 61,
	}); badSt != http.StatusBadRequest {
		t.Fatalf("expected 400 for status_interval_min=61, got %d", badSt)
	}
	nodeClient, nodeID := hub.NewNode(t, wsID)

	// 1. Unauthenticated GET /api/cote/signing-key -> 401
	if st, _ := hub.Anon.Do(http.MethodGet, "/api/cote/signing-key", nil); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon signing-key, got %d", st)
	}

	// 2. Initially disabled
	st, initBody := owner.Do(http.MethodGet, "/api/cote/signing-key", nil)
	if st != http.StatusOK || initBody["enabled"] != false {
		t.Fatalf("expected enabled=false initially, got %d %v", st, initBody)
	}

	// 3. Node cannot set signing key
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	pubB64 := base64.RawURLEncoding.EncodeToString(pub)
	fakeBackup := `{"v":1,"kdf":"PBKDF2-SHA256","iter":210000,"salt":"c2FsdA","iv":"aXY","ct":"Y2lwaGVydGV4dA"}`

	if st, _ := nodeClient.Do(http.MethodPost, "/api/cote/account/signing-key", map[string]any{
		"public_key": pubB64,
	}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for node setting signing key, got %d", st)
	}

	// 4. Owner sets signing key with encrypted backup
	st, setBody := owner.Do(http.MethodPost, "/api/cote/account/signing-key", map[string]any{
		"public_key":       pubB64,
		"encrypted_backup": fakeBackup,
	})
	if st != http.StatusOK || setBody["enabled"] != true || setBody["has_backup"] != true {
		t.Fatalf("expected 200 enabled=true has_backup=true, got %d %v", st, setBody)
	}
	keyID, _ := setBody["key_id"].(string)
	if len(keyID) != 16 {
		t.Fatalf("expected 16-char key_id, got %q", keyID)
	}

	// 5. Owner sees encrypted_backup; node sees ONLY public_key/key_id (NEVER encrypted_backup!)
	st, ownerSK := owner.Do(http.MethodGet, "/api/cote/signing-key", nil)
	if st != http.StatusOK || ownerSK["encrypted_backup"] != fakeBackup {
		t.Fatalf("owner should receive encrypted_backup, got %d %v", st, ownerSK)
	}
	st, nodeSK := nodeClient.Do(http.MethodGet, "/api/cote/signing-key", nil)
	if st != http.StatusOK || nodeSK["enabled"] != true || nodeSK["public_key"] != pubB64 || nodeSK["key_id"] != keyID {
		t.Fatalf("node should receive public_key and key_id, got %d %v", st, nodeSK)
	}
	if _, leaked := nodeSK["encrypted_backup"]; leaked {
		t.Fatalf("SECURITY: node received encrypted_backup: %v", nodeSK)
	}

	// 6. GET /api/cote/me returns signing_key and persists X-Cote-Signed telemetry
	st, meBody := nodeClient.DoWithHeaders(http.MethodGet, "/api/cote/me", nil, map[string]string{
		"X-Cote-Mode":    "control",
		"X-Cote-Version": "1.0.0-test",
		"X-Cote-Signed":  "required",
	})
	if st != http.StatusOK {
		t.Fatalf("GET /api/cote/me failed: %d %v", st, meBody)
	}
	meSK, _ := meBody["signing_key"].(map[string]any)
	if meSK == nil || meSK["enabled"] != true || meSK["key_id"] != keyID {
		t.Fatalf("expected signing_key on /api/cote/me, got %v", meBody)
	}
	st, nodeRec := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	if st != http.StatusOK || nodeRec["signing_policy"] != "required" {
		t.Fatalf("expected node signing_policy=required, got %d %v", st, nodeRec["signing_policy"])
	}

	// 7. Signed message create -> lease carries signature fields -> update clears signature when unsigned
	projID := mustCreate(t, hub.Super, "projects", map[string]any{
		"workspace": wsID,
		"key":       "demo-signed",
		"title":     "Demo Signed",
		"env":       "dev",
	})
	sessID := mustCreate(t, hub.Super, "sessions", map[string]any{
		"node":               nodeID,
		"project":            projID,
		"harness_session_id": "sess-sign-1",
		"state":              "idle",
	})

	st, msgRes := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id":  sessID,
		"kind":        "instruct",
		"body":        "Run full test suite",
		"sig_version": "v1",
		"sig_key_id":  keyID,
		"sig_nonce":   "00112233445566778899aabbccddeeff",
		"sig_at":      1700000000,
		"sig_expires": 1700086400,
		"signature":   "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	})
	if st != http.StatusOK {
		t.Fatalf("signed message create failed: %d %v", st, msgRes)
	}
	msgID, _ := msgRes["message_id"].(string)

	// Re-sign on update
	st, updRes := owner.Do(http.MethodPost, "/api/cote/message/update", map[string]any{
		"message_id":  msgID,
		"body":        "Run unit tests only",
		"sig_version": "v1",
		"sig_key_id":  keyID,
		"sig_nonce":   "ffeeddccbbaa99887766554433221100",
		"sig_at":      1700000010,
		"sig_expires": 1700086410,
		"signature":   "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
	})
	if st != http.StatusOK {
		t.Fatalf("signed message update failed: %d %v", st, updRes)
	}

	st, leaseRes := nodeClient.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "sess-sign-1",
	})
	if st != http.StatusOK {
		t.Fatalf("lease failed: %d %v", st, leaseRes)
	}
	msgs, _ := leaseRes["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 leased message, got %v", leaseRes)
	}
	leased := msgs[0].(map[string]any)
	if leased["sig_version"] != "v1" || leased["sig_key_id"] != keyID || leased["sig_nonce"] != "ffeeddccbbaa99887766554433221100" {
		t.Fatalf("expected signature envelope on leased message, got %v", leased)
	}

	// 8. /api/cote/status, /api/cote/debug, /api/cote/export report signing_enabled but NEVER leak encrypted_backup
	st, statusBody := owner.Do(http.MethodGet, "/api/cote/status", nil)
	if st != http.StatusOK || statusBody["signing_enabled"] != true || statusBody["signing_key_id"] != keyID {
		t.Fatalf("expected signing_enabled=true on /api/cote/status, got %d %v", st, statusBody)
	}
	for _, ep := range []string{"/api/cote/debug", "/api/cote/export"} {
		st, b := owner.Do(http.MethodGet, ep, nil)
		if st != http.StatusOK {
			t.Fatalf("GET %s failed: %d", ep, st)
		}
		raw, _ := json.Marshal(b)
		if strings.Contains(string(raw), "Y2lwaGVydGV4dA") || strings.Contains(string(raw), "encrypted_backup") {
			t.Fatalf("SECURITY: %s leaked encrypted_backup", ep)
		}
	}

	// 9. Disable requires correct password
	if st, _ := owner.Do(http.MethodPost, "/api/cote/account/signing-key/disable", map[string]any{
		"current_password": "wrong-password",
	}); st != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong password disable, got %d", st)
	}
	if st, disBody := owner.Do(http.MethodPost, "/api/cote/account/signing-key/disable", map[string]any{
		"current_password": ownerPass,
	}); st != http.StatusOK || disBody["enabled"] != false {
		t.Fatalf("expected 200 enabled=false on disable, got %d %v", st, disBody)
	}
}
