package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/secrets"
)

func initTestGitRepo(t *testing.T, dir, remote string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	if remote != "" {
		run("remote", "add", "origin", remote)
	}
}

func TestContextFetchesCurrentRepoSummary(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	repoDir := filepath.Join(tmp, "demo-api")
	initTestGitRepo(t, repoDir, "git@github.com:Acme/demo-api.git")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-acme"),
				"record": map[string]any{"id": "node-acme"},
			})
		case "/api/collections/projects/records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":        "proj-1",
						"workspace": "ws-acme",
						"key":       "github.com/acme/demo-api",
						"title":     "Demo API",
						"goal":      "Core backend service",
						"status":    "All P0 tests passing",
					},
				},
			})
		case "/api/collections/sessions/records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":                 "sess-rec-1",
						"project":            "proj-1",
						"harness_session_id": "agy-1",
						"state":              "working",
					},
				},
			})
		case "/api/collections/events/records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":      "ev-1",
						"session": "sess-rec-1",
						"type":    "status",
						"at":      "2026-12-13 15:00:00.000Z",
						"payload": map[string]any{"text": "Finished auth middleware"},
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if err := secrets.Store("antigravity/node-acme", "demo-pw"); err != nil {
		t.Fatalf("store secret: %v", err)
	}
	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {
				HubURL:  srv.URL,
				ModeCap: config.ModeMonitor,
				Nodes: map[string]config.NodeRef{
					"antigravity/ws-acme": {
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
	if err := os.WriteFile(filepath.Join(config.ConfigDir(), "rules.yaml"), []byte("- match: \"github.com/acme/*\"\n  workspace: Acme\n"), 0600); err != nil {
		t.Fatalf("write rules: %v", err)
	}

	origWD, _ := os.Getwd()
	if err := os.Chdir(repoDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout, stderr bytes.Buffer
	code := RunContext([]string{"--harness", "antigravity"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunContext failed (%d): %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Demo API", "Core backend service", "All P0 tests passing", "Finished auth middleware"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in context output, got:\n%s", want, out)
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = RunContext([]string{"--harness", "antigravity", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunContext --json failed (%d): %s", code, stderr.String())
	}
	var ctxResp ContextReport
	if err := json.Unmarshal(stdout.Bytes(), &ctxResp); err != nil {
		t.Fatalf("unmarshal context JSON: %v (raw=%q)", err, stdout.String())
	}
	if ctxResp.Project == nil || ctxResp.Project.Title != "Demo API" || len(ctxResp.Events) != 1 {
		t.Fatalf("unexpected context JSON: %+v", ctxResp)
	}
}
