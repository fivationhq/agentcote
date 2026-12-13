package cmd

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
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
