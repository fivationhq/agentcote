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
	"sync/atomic"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/secrets"
)

func setupControlEnv(t *testing.T, hubURL, modeCap string) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	if err := secrets.Store("claude-code/node-acme", "demo-pw"); err != nil {
		t.Fatalf("store secret: %v", err)
	}
	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {
				HubURL:  hubURL,
				ModeCap: modeCap,
				Nodes: map[string]config.NodeRef{
					"claude-code/ws-acme": {
						NodeID:        "node-acme",
						Identity:      "node-acme@nodes.local",
						WorkspaceID:   "ws-acme",
						WorkspaceName: "Acme",
					},
				},
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(config.ConfigDir(), "rules.yaml"), []byte("- match: \"*\"\n  workspace: Acme\n"), 0600); err != nil {
		t.Fatalf("write rules: %v", err)
	}
	projDir := filepath.Join(tmp, "demo-api")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatalf("mkdir proj: %v", err)
	}
	return projDir
}

func TestModeSetControlAndMonitor(t *testing.T) {
	setupControlEnv(t, "https://cote.example.com", config.ModeMonitor)

	var stdout, stderr bytes.Buffer
	if code := RunMode([]string{}, &stdout, &stderr); code != 0 {
		t.Fatalf("RunMode get failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "monitor") {
		t.Fatalf("expected monitor mode, got %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunMode([]string{"set", "control"}, &stdout, &stderr); code != 0 {
		t.Fatalf("RunMode set control failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "remote_approval") {
		t.Fatalf("expected remote_approval notice, got %q", stdout.String())
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	prof, err := cfg.Active("")
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	if prof.ModeCap != config.ModeControl {
		t.Fatalf("ModeCap = %q, want %q", prof.ModeCap, config.ModeControl)
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunMode([]string{"set", "monitor"}, &stdout, &stderr); code != 0 {
		t.Fatalf("RunMode set monitor failed (%d): %s", code, stderr.String())
	}
	cfg, _ = config.Load()
	prof, _ = cfg.Active("")
	if prof.ModeCap != config.ModeMonitor {
		t.Fatalf("ModeCap = %q, want %q", prof.ModeCap, config.ModeMonitor)
	}
}

func TestInboxMonitorModeNoHTTPNoStdout(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	projDir := setupControlEnv(t, srv.URL, config.ModeMonitor)
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout, stderr bytes.Buffer
	code := RunInbox([]string{"--harness", "claude-code", "--from-stop-hook"}, strings.NewReader(`{"session_id":"s-mon"}`), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout in monitor mode, got %q", stdout.String())
	}
	if hits.Load() != 0 {
		t.Fatalf("expected 0 HTTP calls in monitor mode, got %d", hits.Load())
	}
}

func TestInboxControlModeLeasesAcksAndDedups(t *testing.T) {
	var mu sync.Mutex
	var ackedIDs []string
	var ackedGen string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-acme"),
				"record": map[string]any{"id": "node-acme"},
			})
		case "/api/cote/lease":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session_id": "sess-1",
				"lease_gen":  "GEN1234567890ABC",
				"messages": []map[string]any{
					{"id": "msg-1", "kind": "answer", "choice": "RRULE", "body": "Use RRULE", "seq": 1},
					{"id": "msg-2", "kind": "instruct", "body": "Add unit tests", "seq": 2},
				},
			})
		case "/api/cote/ack":
			var req struct {
				MessageIDs []string `json:"message_ids"`
				LeaseGen   string   `json:"lease_gen"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			mu.Lock()
			ackedIDs = append([]string(nil), req.MessageIDs...)
			ackedGen = req.LeaseGen
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"acked": len(req.MessageIDs)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	projDir := setupControlEnv(t, srv.URL, config.ModeControl)
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	// First call: leases, acks, emits exact block JSON.
	var stdout, stderr bytes.Buffer
	code := RunInbox([]string{"--harness", "claude-code", "--from-stop-hook"}, strings.NewReader(`{"session_id":"s-ctrl"}`), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("first RunInbox failed (%d): stderr=%q", code, stderr.String())
	}

	var hookOut struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &hookOut); err != nil {
		t.Fatalf("unmarshal stop hook stdout: %v (raw=%q)", err, stdout.String())
	}
	if hookOut.Decision != "block" {
		t.Fatalf("decision = %q, want block", hookOut.Decision)
	}
	if !strings.Contains(hookOut.Reason, "[AgentCote — Owner answer]") || !strings.Contains(hookOut.Reason, "[AgentCote — Owner instruction]") {
		t.Fatalf("unexpected formatted reason: %q", hookOut.Reason)
	}
	if ackedGen != "GEN1234567890ABC" || len(ackedIDs) != 2 {
		t.Fatalf("unexpected ack: gen=%q ids=%v", ackedGen, ackedIDs)
	}

	// Verify delivered-messages.json mode 0600.
	info, err := os.Stat(filepath.Join(config.StateDir(), "delivered-messages.json"))
	if err != nil {
		t.Fatalf("stat delivered-messages.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected mode 0600, got %04o", perm)
	}

	// Second call simulating replay of same IDs: deduped locally, empty stdout!
	stdout.Reset()
	stderr.Reset()
	code = RunInbox([]string{"--harness", "claude-code", "--from-stop-hook"}, strings.NewReader(`{"session_id":"s-ctrl"}`), &stdout, &stderr)
	if code != 0 {
		t.Fatalf("replay RunInbox failed (%d)", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout on duplicate replay, got %q", stdout.String())
	}
}

func TestInboxHubDownReturnsFast(t *testing.T) {
	done := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(10 * time.Second):
		case <-r.Context().Done():
		case <-done:
		}
	}))
	defer func() {
		close(done)
		srv.Close()
	}()

	projDir := setupControlEnv(t, srv.URL, config.ModeControl)
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout, stderr bytes.Buffer
	start := time.Now()
	code := RunInbox([]string{"--harness", "claude-code", "--from-stop-hook"}, strings.NewReader(`{"session_id":"s-down"}`), &stdout, &stderr)
	elapsed := time.Since(start)
	if code != 0 {
		t.Fatalf("expected exit 0 when hub down, got %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected empty stdout when hub down, got %q", stdout.String())
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("inbox took too long when hub down: %v", elapsed)
	}
}

func TestDoctorSmokeRoundTrip(t *testing.T) {
	var mu sync.Mutex
	var steps []string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-acme"),
				"record": map[string]any{"id": "node-acme"},
			})
		case "/api/cote/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"node_id":   "node-acme",
				"workspace": "ws-acme",
			})
		case "/api/cote/event":
			var ev struct {
				Type string `json:"type"`
			}
			_ = json.NewDecoder(r.Body).Decode(&ev)
			mu.Lock()
			steps = append(steps, "event:"+ev.Type)
			mu.Unlock()
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/cote/lease":
			mu.Lock()
			steps = append(steps, "lease")
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"session_id": "s-smoke",
				"lease_gen":  "",
				"messages":   []any{},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	projDir := setupControlEnv(t, srv.URL, config.ModeControl)
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout, stderr bytes.Buffer
	code := RunDoctor([]string{"--harness", "claude-code", "--smoke", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("doctor --smoke failed (%d): stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	var report DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal doctor JSON: %v", err)
	}
	if report.ModeCap != config.ModeControl {
		t.Fatalf("report.ModeCap = %q, want control", report.ModeCap)
	}
	smokeChk, ok := findCheck(report.Checks, "smoke_test")
	if !ok || !smokeChk.OK || !smokeChk.Required {
		t.Fatalf("expected required smoke_test ok=true, got %+v (present=%v)", smokeChk, ok)
	}

	wantSteps := []string{"event:session.start", "event:status", "event:turn.end", "lease", "event:session.end"}
	if len(steps) != len(wantSteps) {
		t.Fatalf("smoke steps = %v, want %v", steps, wantSteps)
	}
	for i := range wantSteps {
		if steps[i] != wantSteps[i] {
			t.Fatalf("smoke step[%d] = %q, want %q (all=%v)", i, steps[i], wantSteps[i], steps)
		}
	}
}

func TestListenStopHookMonitorAndRewake(t *testing.T) {
	var httpCalls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&httpCalls, 1)
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_, _ = w.Write([]byte(`{"token":"tok-listen","record":{"id":"node-acme"}}`))
		case "/api/cote/lease":
			_, _ = w.Write([]byte(`{"session_id":"s1","lease_gen":"lg1","messages":[{"id":"m-listen-1","kind":"instruct","body":"Wake up idle session","seq":1}]}`))
		case "/api/cote/ack":
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// 1. Monitor mode: --from-stop-hook exits 0 immediately with 0 HTTP calls
	projDir := setupControlEnv(t, srv.URL, config.ModeMonitor)
	origWD, _ := os.Getwd()
	_ = os.Chdir(projDir)
	defer func() { _ = os.Chdir(origWD) }()

	var out, errBuf bytes.Buffer
	code := RunListen([]string{"--harness", "claude-code", "--rewake", "--from-stop-hook"}, strings.NewReader(`{"session_id":"s1"}`), &out, &errBuf)
	if code != 0 || out.Len() != 0 || errBuf.Len() != 0 || atomic.LoadInt32(&httpCalls) != 0 {
		t.Fatalf("monitor-mode listen must exit 0 silently with 0 HTTP calls: code=%d out=%q err=%q calls=%d", code, out.String(), errBuf.String(), httpCalls)
	}

	// 2. Control mode: --rewake --from-stop-hook reads session_id from stdin, delivers to stderr, and exits 2
	projDir2 := setupControlEnv(t, srv.URL, config.ModeControl)
	_ = os.Chdir(projDir2)
	out.Reset()
	errBuf.Reset()
	code = RunListen([]string{"--harness", "claude-code", "--rewake", "--from-stop-hook"}, strings.NewReader(`{"session_id":"s1"}`), &out, &errBuf)
	if code != 2 || !strings.Contains(errBuf.String(), "Wake up idle session") {
		t.Fatalf("control-mode listen --rewake expected exit 2 with stderr message, got code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
}
