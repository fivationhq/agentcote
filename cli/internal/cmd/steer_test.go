package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/secrets"
)

func TestOwnerLoginLsWatchAndSteer(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	var gotKind, gotBody, gotSession, gotAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/cote/auth/qr/redeem":
			var req struct {
				Code string `json:"code"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req.Code != "ABCD-EFGH" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true,"token":"owner-jwt-123","record":{"email":"owner@example.com"}}`))
		case "/api/cote/sessions":
			if r.Header.Get("Authorization") != "Bearer owner-jwt-123" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"sessions":[{"id":"sess_1","project_title":"Demo API","state":"needs_you","harness":"claude-code","machine":"macbook","last_event_at":"` + time.Now().UTC().Add(-2*time.Minute).Format(time.RFC3339) + `","open_request":"Approve migration?"}]}`))
		case "/api/cote/message":
			gotAuth = r.Header.Get("Authorization")
			var req struct {
				SessionID string `json:"session_id"`
				Kind      string `json:"kind"`
				Body      string `json:"body"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			gotSession = req.SessionID
			gotKind = req.Kind
			gotBody = req.Body
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"id":"msg_42"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Save profile first
	cfg := &config.Config{
		Default: "default",
		Profiles: map[string]config.Profile{
			"default": {HubURL: srv.URL, ModeCap: config.ModeMonitor},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}

	// 1. Steer before owner-login prints friendly guidance
	var out, errBuf bytes.Buffer
	if code := RunSteer([]string{"--session", "sess_1", "--text", "hello"}, &out, &errBuf); code == 0 {
		t.Fatalf("expected error when not logged in as owner")
	}
	if !strings.Contains(errBuf.String(), "cote owner-login --code") {
		t.Fatalf("expected owner-login hint, got %q", errBuf.String())
	}

	// 2. owner-login redeems code and saves token
	out.Reset()
	errBuf.Reset()
	if code := RunOwnerLogin([]string{"--code", "ABCD-EFGH"}, &out, &errBuf); code != 0 {
		t.Fatalf("owner-login failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "owner@example.com") {
		t.Fatalf("expected email in owner-login output, got %q", out.String())
	}
	if !strings.Contains(out.String(), "cote owner-login --clear") {
		t.Fatalf("expected a note about the saved login, got %q", out.String())
	}

	// 3. cote ls prints active session table
	out.Reset()
	errBuf.Reset()
	if code := RunLs([]string{}, &out, &errBuf); code != 0 {
		t.Fatalf("ls failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Demo API") || !strings.Contains(out.String(), "Approve migration?") {
		t.Fatalf("unexpected ls output: %q", out.String())
	}

	// 4. cote ls --json
	out.Reset()
	errBuf.Reset()
	if code := RunLs([]string{"--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("ls --json failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"sess_1"`) {
		t.Fatalf("unexpected ls --json output: %q", out.String())
	}

	// 5. cote watch loop exits cleanly on cancel
	out.Reset()
	errBuf.Reset()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if code := runWatchLoop(ctx, time.Second, "", "", "", &out, &errBuf); code != 0 {
		t.Fatalf("watch loop failed: code=%d", code)
	}
	if !strings.Contains(out.String(), "Demo API") {
		t.Fatalf("expected watch output to include Demo API, got %q", out.String())
	}

	// 6. cote steer maps --kind instruction -> instruct
	out.Reset()
	errBuf.Reset()
	if code := RunSteer([]string{"--session", "sess_1", "--text", "Run go test", "--kind", "instruction"}, &out, &errBuf); code != 0 {
		t.Fatalf("steer failed: code=%d err=%s", code, errBuf.String())
	}
	if gotAuth != "Bearer owner-jwt-123" || gotSession != "sess_1" || gotKind != "instruct" || gotBody != "Run go test" {
		t.Fatalf("unexpected steer request: auth=%q sess=%q kind=%q body=%q", gotAuth, gotSession, gotKind, gotBody)
	}
}

func TestSessionsTableCleansEveryField(t *testing.T) {
	evil := "x\x1b[2J\x1b]0;title\x07\u009b1Ay"
	var out bytes.Buffer
	printSessionsTable(&out, []coteclient.SessionSummary{
		{ID: evil, ProjectTitle: evil, State: evil, Harness: evil, NodeLabel: evil, LastEventAt: evil, OpenRequest: map[string]any{"summary": evil}},
		{ID: "s2", ProjectKey: evil, Machine: evil, OpenRequest: evil},
	}, time.Now())
	if strings.ContainsAny(out.String(), "\x1b\x07\u009b") {
		t.Fatalf("control codes reach the terminal: %q", out.String())
	}
	if !strings.Contains(out.String(), "x1Ay") {
		t.Fatalf("the text itself is missing: %q", out.String())
	}
}

// ownerCreds saves a login, a signing key and a pinned key the way the real commands leave them.
func ownerCreds(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_SECRETS_BACKEND", "file")
	cfg := &config.Config{Default: "prod", Profiles: map[string]config.Profile{
		"prod": {HubURL: "https://cote.example.com", OwnerPubKey: "pub", OwnerKeyID: "id", RequireSignedControl: true},
	}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"owner:prod", "signing-seed:prod", "claude-code/node1"} {
		if err := secrets.Store(id, "demo"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOwnerLoginClear(t *testing.T) {
	ownerCreds(t)
	for i := 0; i < 2; i++ { // the second time there is nothing to remove
		var out, errBuf bytes.Buffer
		if code := RunOwnerLogin([]string{"--clear"}, &out, &errBuf); code != 0 {
			t.Fatalf("run %d: exit %d, %s", i+1, code, errBuf.String())
		}
		if want := "✓ Removed the saved owner login and signing key for profile \"prod\".\n"; out.String() != want {
			t.Fatalf("output %q", out.String())
		}
	}
	for id, kept := range map[string]bool{"owner:prod": false, "signing-seed:prod": false, "claude-code/node1": true} {
		if v, _ := secrets.Load(id); (v != "") != kept {
			t.Errorf("%s: value %q, kept should be %v", id, v, kept)
		}
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if p := cfg.Profiles["prod"]; p.OwnerPubKey != "pub" || p.OwnerKeyID != "id" || !p.RequireSignedControl {
		t.Errorf("the signature rule must stay: %+v", p)
	}
}

func TestOwnerLoginClearReportsFailure(t *testing.T) {
	ownerCreds(t)
	path := filepath.Join(config.ConfigDir(), "secrets.json")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	if code := RunOwnerLogin([]string{"--clear"}, &out, &errBuf); code != 1 || out.Len() != 0 {
		t.Fatalf("exit %d, output %q", code, out.String())
	}
	for _, want := range []string{"owner login", "signing key"} {
		if !strings.Contains(errBuf.String(), want) {
			t.Errorf("stderr doesn't name the %s: %q", want, errBuf.String())
		}
	}
}
