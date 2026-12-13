package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agentcote/cli/internal/claudecode"
	"agentcote/cli/internal/harness"
)

func TestEmitDisabledByEnvAndDotfile(t *testing.T) {
	var mu sync.Mutex
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"token":"tok","event_id":"e1"}`))
	}))
	defer srv.Close()

	projDir := setupEmitEnv(t, srv.URL, "- match: \"*\"\n  workspace: Acme\n", true)
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	// 1. COTE_DISABLED=1 silences emit
	t.Setenv("COTE_DISABLED", "1")
	var out bytes.Buffer
	code := RunEmit(
		[]string{"--harness", "claude-code", "--from-hook", "SessionStart"},
		strings.NewReader(`{"session_id":"s-disabled-env"}`),
		&out,
	)
	if code != 0 || out.Len() != 0 {
		t.Fatalf("expected exit 0 and empty stdout with COTE_DISABLED=1, got code=%d out=%q", code, out.String())
	}
	mu.Lock()
	if calls != 0 {
		mu.Unlock()
		t.Fatalf("expected 0 HTTP calls with COTE_DISABLED=1, got %d", calls)
	}
	mu.Unlock()

	// 2. .cote-disable marker file silences emit
	t.Setenv("COTE_DISABLED", "")
	if err := os.WriteFile(filepath.Join(projDir, ".cote-disable"), []byte(""), 0o600); err != nil {
		t.Fatalf("write .cote-disable: %v", err)
	}
	out.Reset()
	code = RunEmit(
		[]string{"--harness", "claude-code", "--from-hook", "SessionStart"},
		strings.NewReader(`{"session_id":"s-disabled-file"}`),
		&out,
	)
	if code != 0 || out.Len() != 0 {
		t.Fatalf("expected exit 0 and empty stdout with .cote-disable, got code=%d out=%q", code, out.String())
	}
	mu.Lock()
	if calls != 0 {
		mu.Unlock()
		t.Fatalf("expected 0 HTTP calls with .cote-disable, got %d", calls)
	}
	mu.Unlock()
}

func TestSetupHarnessDisable(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	t.Setenv("COTE_SKILLS_DIR", skillsDir)
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))

	var out, errBuf bytes.Buffer
	if code := RunSetupHarness([]string{"--harness", "antigravity"}, &out, &errBuf); code != 0 {
		t.Fatalf("setup-harness antigravity failed: %d %s", code, errBuf.String())
	}
	if !harness.IsInstalled("antigravity") {
		t.Fatalf("expected antigravity skill installed")
	}

	out.Reset()
	errBuf.Reset()
	if code := RunSetupHarness([]string{"--harness", "antigravity", "--disable"}, &out, &errBuf); code != 0 {
		t.Fatalf("setup-harness --disable failed: %d %s", code, errBuf.String())
	}
	if harness.IsInstalled("antigravity") {
		t.Fatalf("expected antigravity skill disabled/removed")
	}
}

func TestClaudeCodePluginHooksRoundTrip(t *testing.T) {
	type recordedEvent struct {
		Type             string         `json:"type"`
		HarnessSessionID string         `json:"harness_session_id"`
		Payload          map[string]any `json:"payload"`
	}
	var mu sync.Mutex
	var events []recordedEvent

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"node-jwt-test","record":{"id":"node-acme"}}`))
		case "/api/cote/event":
			var ev recordedEvent
			if err := json.NewDecoder(r.Body).Decode(&ev); err == nil {
				mu.Lock()
				events = append(events, ev)
				mu.Unlock()
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"event_id":"ev1","session_id":"sess1","project_id":"proj1"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	projDir := setupEmitEnv(t, srv.URL, "- match: \"*\"\n  workspace: Acme\n", true)
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	// 1. SessionStart
	var out, errBuf bytes.Buffer
	if code := RunEmit([]string{"--harness", "claude-code", "--from-hook", "SessionStart"}, strings.NewReader(`{"session_id":"cc-e2e-1"}`), &out); code != 0 || out.Len() != 0 {
		t.Fatalf("SessionStart failed: code=%d out=%q", code, out.String())
	}

	// 2. Manual status update via `cote status` (picks up cc-e2e-1 from last-session)
	out.Reset()
	errBuf.Reset()
	if code := RunStatus([]string{"--harness", "claude-code", "Running unit tests"}, &out, &errBuf); code != 0 {
		t.Fatalf("cote status failed: code=%d err=%s", code, errBuf.String())
	}

	// 3. PreToolUse AskUserQuestion -> question event with text & options
	out.Reset()
	qIn := `{"session_id":"cc-e2e-1","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Deploy to staging?","options":[{"label":"Yes"},{"label":"No"}]}]}}`
	if code := RunEmit([]string{"--harness", "claude-code", "--from-hook", "PreToolUse"}, strings.NewReader(qIn), &out); code != 0 || out.Len() != 0 {
		t.Fatalf("PreToolUse AskUserQuestion failed: code=%d out=%q", code, out.String())
	}

	// 4. PermissionRequest -> permission.request event
	out.Reset()
	permIn := `{"session_id":"cc-e2e-1","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`
	if code := RunEmit([]string{"--harness", "claude-code", "--from-hook", "PermissionRequest"}, strings.NewReader(permIn), &out); code != 0 || out.Len() != 0 {
		t.Fatalf("PermissionRequest failed: code=%d out=%q", code, out.String())
	}

	// 5. PostToolUse when overdue -> fixed reminder on stdout, zero network calls
	_ = claudecode.TouchLastStatus("cc-e2e-1", time.Now().Add(-45*time.Minute))
	out.Reset()
	if code := RunEmit([]string{"--harness", "claude-code", "--from-hook", "PostToolUse"}, strings.NewReader(`{"session_id":"cc-e2e-1","tool_name":"Read"}`), &out); code != 0 {
		t.Fatalf("PostToolUse failed: code=%d", code)
	}
	if strings.TrimSpace(out.String()) != claudecode.ReminderJSON {
		t.Fatalf("expected fixed ReminderJSON on overdue PostToolUse, got: %q", out.String())
	}

	// 6. Stop -> turn.end, 7. SessionEnd -> session.end
	out.Reset()
	if code := RunEmit([]string{"--harness", "claude-code", "--from-hook", "Stop"}, strings.NewReader(`{"session_id":"cc-e2e-1"}`), &out); code != 0 {
		t.Fatalf("Stop failed: code=%d", code)
	}
	if code := RunEmit([]string{"--harness", "claude-code", "--from-hook", "SessionEnd"}, strings.NewReader(`{"session_id":"cc-e2e-1"}`), &out); code != 0 {
		t.Fatalf("SessionEnd failed: code=%d", code)
	}

	mu.Lock()
	defer mu.Unlock()
	wantTypes := []string{"session.start", "status", "question", "permission.request", "turn.end", "session.end"}
	if len(events) != len(wantTypes) {
		t.Fatalf("expected %d events (%v), got %d: %+v", len(wantTypes), wantTypes, len(events), events)
	}
	for i, wt := range wantTypes {
		if events[i].Type != wt {
			t.Fatalf("event[%d] type=%q, want %q", i, events[i].Type, wt)
		}
		if events[i].HarnessSessionID != "cc-e2e-1" {
			t.Fatalf("event[%d] session_id=%q, want cc-e2e-1", i, events[i].HarnessSessionID)
		}
	}
	if events[2].Payload["text"] != "Deploy to staging?" {
		t.Fatalf("unexpected question payload: %v", events[2].Payload)
	}
}
