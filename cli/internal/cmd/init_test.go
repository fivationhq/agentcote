package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agent-hub/cli/internal/config"
	"agent-hub/cli/internal/harness"
	"agent-hub/cli/internal/rules"
)

func TestInitConfiguresRulesHarnessAndEnrolls(t *testing.T) {
	origPoll := enrollPollInterval
	enrollPollInterval = 10 * time.Millisecond
	defer func() { enrollPollInterval = origPoll }()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("AGENT_HUB_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("HUB_SECRETS_BACKEND", "file")

	var enrollStarts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/api/hub/enroll/start":
			enrollStarts.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"enroll_id":   "enr-1",
				"code":        "ABCD2345",
				"poll_secret": "poll-secret-1",
				"expires":     time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339),
			})
		case "/api/hub/enroll/poll":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "approved",
				"credentials": []map[string]any{
					{
						"workspace_id":   "ws-personal",
						"workspace_name": "Personal",
						"node_id":        "node-agy-1",
						"identity":       "node-agy-1@nodes.local",
						"password":       "demo-node-password-40chars",
					},
				},
			})
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-agy-1"),
				"record": map[string]any{"id": "node-agy-1"},
			})
		case "/api/hub/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"node_id":   "node-agy-1",
				"workspace": "ws-personal",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var stdout, stderr bytes.Buffer
	code := RunInit([]string{"--hub", srv.URL, "--harness", "antigravity", "--workspace", "Personal"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunInit failed (code=%d): stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if enrollStarts.Load() != 1 {
		t.Fatalf("expected 1 enroll start, got %d", enrollStarts.Load())
	}

	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("config.Load: %v", err)
	}
	prof, err := cfg.Active("")
	if err != nil {
		t.Fatalf("cfg.Active: %v", err)
	}
	if prof.HubURL != srv.URL {
		t.Fatalf("HubURL = %q, want %q", prof.HubURL, srv.URL)
	}
	if _, ok := prof.FindNode("antigravity", "Personal"); !ok {
		t.Fatalf("expected enrolled antigravity/Personal node, got %+v", prof.Nodes)
	}

	ruleList, err := rules.LoadDefault()
	if err != nil || len(ruleList) != 1 || ruleList[0].Workspace != "Personal" {
		t.Fatalf("unexpected rules.yaml: err=%v rules=%+v", err, ruleList)
	}
	if !harness.IsInstalled("antigravity") {
		t.Fatal("expected antigravity project-ops skill installed")
	}

	// Verify doctor passes cleanly.
	var docOut, docErr bytes.Buffer
	if dCode := RunDoctor([]string{"--harness", "antigravity", "--json"}, &docOut, &docErr); dCode != 0 {
		t.Fatalf("doctor after init failed (code=%d): %s", dCode, docOut.String())
	}
}

func TestInitIdempotentWhenAlreadyEnrolled(t *testing.T) {
	origPoll := enrollPollInterval
	enrollPollInterval = 10 * time.Millisecond
	defer func() { enrollPollInterval = origPoll }()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("AGENT_HUB_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("HUB_SECRETS_BACKEND", "file")

	var enrollStarts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/api/hub/enroll/start":
			enrollStarts.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"enroll_id":   "enr-1",
				"code":        "ABCD2345",
				"poll_secret": "poll-secret-1",
				"expires":     time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339),
			})
		case "/api/hub/enroll/poll":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "approved",
				"credentials": []map[string]any{
					{
						"workspace_id":   "ws-acme",
						"workspace_name": "Acme",
						"node_id":        "node-agy-2",
						"identity":       "node-agy-2@nodes.local",
						"password":       "demo-node-password-40chars",
					},
				},
			})
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-agy-2"),
				"record": map[string]any{"id": "node-agy-2"},
			})
		case "/api/hub/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"node_id":   "node-agy-2",
				"workspace": "ws-acme",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Pre-populate custom rules.yaml.
	rulesDir := config.ConfigDir()
	if err := os.MkdirAll(rulesDir, 0700); err != nil {
		t.Fatalf("mkdir rulesDir: %v", err)
	}
	customRules := "- match: \"github.com/acme/*\"\n  workspace: Acme\n- match: \"*\"\n  workspace: ask\n"
	rulesPath := filepath.Join(rulesDir, "rules.yaml")
	if err := os.WriteFile(rulesPath, []byte(customRules), 0600); err != nil {
		t.Fatalf("write custom rules: %v", err)
	}

	// First run enrolls once and preserves custom rules.yaml.
	var stdout, stderr bytes.Buffer
	if code := RunInit([]string{"--hub", srv.URL, "--harness", "antigravity", "--workspace", "Personal"}, &stdout, &stderr); code != 0 {
		t.Fatalf("first RunInit failed (code=%d): %s", code, stderr.String())
	}
	if enrollStarts.Load() != 1 {
		t.Fatalf("first run: expected 1 enroll start, got %d", enrollStarts.Load())
	}

	// Second run must NOT overwrite rules.yaml and must NOT re-enroll.
	stdout.Reset()
	stderr.Reset()
	if code := RunInit([]string{"--hub", srv.URL, "--harness", "antigravity", "--workspace", "Personal"}, &stdout, &stderr); code != 0 {
		t.Fatalf("second RunInit failed (code=%d): %s", code, stderr.String())
	}
	if enrollStarts.Load() != 1 {
		t.Fatalf("second run should have skipped enroll, got %d enroll starts", enrollStarts.Load())
	}

	gotRules, err := os.ReadFile(rulesPath)
	if err != nil {
		t.Fatalf("read rules.yaml: %v", err)
	}
	if !strings.Contains(string(gotRules), "github.com/acme/*") {
		t.Fatalf("custom rules.yaml was overwritten: %q", string(gotRules))
	}
}
