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

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/secrets"
)

func TestScanDiscoversGitReposAndRegisters(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	wsRoot := filepath.Join(tmp, "projects")
	initTestGitRepo(t, filepath.Join(wsRoot, "demo-api"), "git@github.com:Acme/demo-api.git")
	initTestGitRepo(t, filepath.Join(wsRoot, "demo-web"), "git@github.com:Personal/demo-web.git")

	var mu sync.Mutex
	var upserted []coteclient.Project
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-acme"),
				"record": map[string]any{"id": "node-acme"},
			})
		case "/api/cote/project":
			var p coteclient.Project
			_ = json.NewDecoder(r.Body).Decode(&p)
			mu.Lock()
			upserted = append(upserted, p)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"project_id": "proj-new"})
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
	rulesYAML := "- match: \"github.com/acme/*\"\n  workspace: Acme\n- match: \"*\"\n  workspace: ask\n"
	if err := os.WriteFile(filepath.Join(config.ConfigDir(), "rules.yaml"), []byte(rulesYAML), 0600); err != nil {
		t.Fatalf("write rules: %v", err)
	}

	// Preview mode: lists both repos, registers 0.
	var stdout, stderr bytes.Buffer
	code := RunScan([]string{"--harness", "antigravity", wsRoot}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunScan preview failed (%d): %s", code, stderr.String())
	}
	preview := stdout.String()
	if !strings.Contains(preview, "demo-api") || !strings.Contains(preview, "Acme") || !strings.Contains(preview, "demo-web") || !strings.Contains(preview, "ask") {
		t.Fatalf("unexpected scan preview:\n%s", preview)
	}
	if len(upserted) != 0 {
		t.Fatalf("preview mode should not register any projects, got %d", len(upserted))
	}

	// Register mode: upserts matched Acme repo, skips ask repo cleanly.
	stdout.Reset()
	stderr.Reset()
	code = RunScan([]string{"--harness", "antigravity", "--register", wsRoot}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunScan --register failed (%d): %s", code, stderr.String())
	}
	if len(upserted) != 1 || upserted[0].Key != "github.com/acme/demo-api" {
		t.Fatalf("expected 1 registered project (github.com/acme/demo-api), got %+v", upserted)
	}
}
