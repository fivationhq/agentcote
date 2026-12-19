package cmd

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/secrets"
	"agentcote/cli/internal/signing"
)

func TestTrustModeAndStrictInboxVerification(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "cfg"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(tmp, "agy-hooks.json"))
	t.Setenv("COTE_SECRET_BACKEND", "file")

	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 10)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	pub := priv.Public().(ed25519.PublicKey)
	pubB64 := base64.RawURLEncoding.EncodeToString(pub)
	keyID := signing.KeyID(pub)
	backupJSON, err := signing.EncryptBackup(seed, "test-passphrase-123")
	if err != nil {
		t.Fatalf("EncryptBackup: %v", err)
	}

	var leasedResp coteclient.LeaseResult
	var ackedIDs []string
	var lastSignedHeader string
	var receivedSteer map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if h := r.Header.Get("X-Cote-Signed"); h != "" {
			lastSignedHeader = h
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "node-jwt-1"})
		case "/api/cote/signing-key":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"enabled":          true,
				"key_id":           keyID,
				"public_key":       pubB64,
				"has_backup":       true,
				"encrypted_backup": backupJSON,
			})
		case "/api/cote/lease":
			_ = json.NewEncoder(w).Encode(leasedResp)
		case "/api/cote/ack":
			var body struct {
				MessageIDs []string `json:"message_ids"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			ackedIDs = append(ackedIDs, body.MessageIDs...)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/api/cote/message":
			_ = json.NewDecoder(r.Body).Decode(&receivedSteer)
			_ = json.NewEncoder(w).Encode(map[string]any{"message_id": "msg-steer-1", "status": "queued"})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		Default: "test",
		Profiles: map[string]config.Profile{
			"test": {
				HubURL:  srv.URL,
				ModeCap: config.ModeControl,
				Nodes: map[string]config.NodeRef{
					"claude-code/ws1": {
						NodeID:        "node1",
						Identity:      "node1@nodes.agentcote.local",
						WorkspaceID:   "ws1",
						WorkspaceName: "Personal",
					},
				},
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save cfg: %v", err)
	}
	if err := secrets.Store("claude-code/node1", "node-pw"); err != nil {
		t.Fatalf("store node secret: %v", err)
	}
	if err := secrets.Store("owner:test", "owner-jwt-1"); err != nil {
		t.Fatalf("store owner secret: %v", err)
	}

	// 1. `cote trust --require-signed --unlock-passphrase`
	t.Setenv("TEST_SIGN_PASS", "test-passphrase-123")
	var out, errBuf bytes.Buffer
	if code := RunTrust([]string{"--unlock-passphrase", "--passphrase-env", "TEST_SIGN_PASS"}, nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "cote owner-login --clear") {
		t.Fatalf("expected a note about the saved key: exit %d, %q", code, out.String())
	}
	out.Reset()
	code := RunTrust([]string{"--require-signed", "--unlock-passphrase", "--passphrase-env", "TEST_SIGN_PASS", "--json"}, nil, &out, &errBuf)
	if code != 0 {
		t.Fatalf("RunTrust failed (%d): %s", code, errBuf.String())
	}
	loaded, _ := config.Load()
	p := loaded.Profiles["test"]
	if p.OwnerPubKey != pubB64 || p.OwnerKeyID != keyID || !p.RequireSignedControl {
		t.Fatalf("unexpected profile after trust: %+v", p)
	}

	// 2. Verify `verifyAndRecordLeased` rejects unsigned, tampered, and replayed messages; accepts valid signed message!
	now := time.Now().UTC()
	validEnv, err := signing.SignControl(priv, "sess-1", "instruct", "Run tests", "", now, time.Hour)
	if err != nil {
		t.Fatalf("SignControl: %v", err)
	}
	tamperedEnv := validEnv
	tamperedEnv.Body = "Run malicious command"

	leasedResp = coteclient.LeaseResult{
		SessionID: "sess-1",
		LeaseGen:  "gen-1",
		Messages: []coteclient.LeasedMessage{
			{ID: "m-unsigned", Kind: "instruct", Body: "Unsigned prompt"},
			{
				ID:         "m-tampered",
				Kind:       tamperedEnv.Kind,
				Body:       tamperedEnv.Body,
				SigVersion: tamperedEnv.SigVersion,
				SigKeyID:   tamperedEnv.SigKeyID,
				SigNonce:   "11111111111111111111111111111111",
				SigAt:      tamperedEnv.SigAt,
				SigExpires: tamperedEnv.SigExpires,
				Signature:  tamperedEnv.Signature,
			},
			{
				ID:         "m-valid",
				Kind:       validEnv.Kind,
				Body:       validEnv.Body,
				SigVersion: validEnv.SigVersion,
				SigKeyID:   validEnv.SigKeyID,
				SigNonce:   validEnv.SigNonce,
				SigAt:      validEnv.SigAt,
				SigExpires: validEnv.SigExpires,
				Signature:  validEnv.Signature,
			},
		},
	}

	client := newCoteClient(srv.URL, 2*time.Second, config.ModeControl)
	var warnBuf bytes.Buffer
	delivered, err := leaseAndAckInbox(client, p.Nodes["claude-code/ws1"], "node-pw", "hs-1", "k1", time.Now(), &p, &warnBuf)
	if err != nil {
		t.Fatalf("leaseAndAckInbox: %v", err)
	}
	if len(delivered) != 1 || delivered[0].ID != "m-valid" {
		t.Fatalf("expected ONLY m-valid delivered, got %+v (warnings: %s)", delivered, warnBuf.String())
	}
	if len(ackedIDs) != 1 || ackedIDs[0] != "m-valid" {
		t.Fatalf("expected ONLY m-valid acked (refused messages must NOT be acked), got %+v", ackedIDs)
	}
	if lastSignedHeader != "required" {
		t.Fatalf("expected X-Cote-Signed=required header, got %q", lastSignedHeader)
	}

	// Replay of same signed nonce under a brand-new message ID MUST be rejected!
	leasedResp.Messages = []coteclient.LeasedMessage{
		{
			ID:         "m-replay-new-id",
			Kind:       validEnv.Kind,
			Body:       validEnv.Body,
			SigVersion: validEnv.SigVersion,
			SigKeyID:   validEnv.SigKeyID,
			SigNonce:   validEnv.SigNonce,
			SigAt:      validEnv.SigAt,
			SigExpires: validEnv.SigExpires,
			Signature:  validEnv.Signature,
		},
	}
	ackedIDs = nil
	delivered2, err := leaseAndAckInbox(client, p.Nodes["claude-code/ws1"], "node-pw", "hs-1", "k1", time.Now(), &p, &warnBuf)
	if err != nil {
		t.Fatalf("leaseAndAckInbox replay: %v", err)
	}
	if len(delivered2) != 0 || len(ackedIDs) != 0 {
		t.Fatalf("expected replayed nonce to be rejected without ack, got delivered=%+v acked=%+v", delivered2, ackedIDs)
	}

	// 3. `cote steer` auto-signs when signing seed is unlocked in keyring!
	out.Reset()
	errBuf.Reset()
	code = RunSteer([]string{"--session", "sess-1", "--text", "Deploy staging", "--json"}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("RunSteer failed (%d): %s", code, errBuf.String())
	}
	if receivedSteer["sig_version"] != "v1" || receivedSteer["sig_key_id"] != keyID || strings.TrimSpace(receivedSteer["signature"].(string)) == "" {
		t.Fatalf("expected signed steer payload, got %+v", receivedSteer)
	}

	// 4. `cote mode` prints signing policy & allows toggling `--allow-unsigned`
	out.Reset()
	errBuf.Reset()
	if code := RunMode([]string{"set", "control", "--allow-unsigned"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunMode --allow-unsigned failed (%d): %s", code, errBuf.String())
	}
	out.Reset()
	if code := RunMode(nil, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "control signing: optional") {
		t.Fatalf("expected optional signing status in RunMode output, got (%d): %s", code, out.String())
	}

	// 5. `cote login` on an existing control profile MUST preserve ModeControl!
	out.Reset()
	errBuf.Reset()
	if code := RunLogin([]string{"--url", srv.URL, "--profile", "test"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunLogin failed (%d): %s", code, errBuf.String())
	}
	reloaded, _ := config.Load()
	if reloaded.Profiles["test"].ModeCap != config.ModeControl {
		t.Fatalf("RunLogin overwrote existing control mode to %q", reloaded.Profiles["test"].ModeCap)
	}
}
