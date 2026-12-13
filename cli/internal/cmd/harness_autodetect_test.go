package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/harness"
	"agentcote/cli/internal/secrets"
)

func TestAutoDetectSingleEnrolledHarness(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	wsRoot := filepath.Join(tmp, "repos")
	repoDir := filepath.Join(wsRoot, "demo-api")
	initTestGitRepo(t, repoDir, "git@github.com:Acme/demo-api.git")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-agy"),
				"record": map[string]any{"id": "node-agy"},
			})
		case "/api/cote/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"node_id":   "node-agy",
				"workspace": "ws-acme",
			})
		case "/api/cote/project":
			_ = json.NewEncoder(w).Encode(map[string]any{"project_id": "proj-1"})
		case "/api/collections/projects/records":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":        "proj-1",
						"workspace": "ws-acme",
						"key":       "github.com/acme/demo-api",
						"title":     "Demo API",
						"goal":      "Goal",
						"status":    "Init",
					},
				},
			})
		case "/api/collections/sessions/records":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		case "/api/collections/events/records":
			_ = json.NewEncoder(w).Encode(map[string]any{"items": []any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	if err := secrets.Store("antigravity/node-agy", "demo-pw"); err != nil {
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
						NodeID:        "node-agy",
						Identity:      "node-agy@nodes.local",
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
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	if err := harness.Install("antigravity"); err != nil {
		t.Fatalf("install antigravity skill: %v", err)
	}

	origWD, _ := os.Getwd()
	if err := os.Chdir(repoDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	// 1. cote doctor (no --harness)
	var stdout, stderr bytes.Buffer
	if code := RunDoctor([]string{"--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("doctor without --harness failed (%d): stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	var report DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal doctor JSON: %v", err)
	}
	if report.Harness != "antigravity" || !report.Ready {
		t.Fatalf("expected auto-detected harness=antigravity and ready=true, got %+v", report)
	}

	// 2. cote add (no --harness)
	stdout.Reset()
	stderr.Reset()
	if code := runAddWithIO([]string{"--workspace", "Acme", "--title", "Demo API", "--goal", "Goal", "--status", "Init"}, strings.NewReader(""), false, &stdout, &stderr); code != 0 {
		t.Fatalf("add without --harness failed (%d): %s", code, stderr.String())
	}

	// 3. cote projects (no --harness)
	stdout.Reset()
	stderr.Reset()
	if code := RunProjects([]string{"--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("projects without --harness failed (%d): %s", code, stderr.String())
	}

	// 4. cote context (no --harness)
	stdout.Reset()
	stderr.Reset()
	if code := RunContext([]string{"--json"}, &stdout, &stderr); code != 0 {
		t.Fatalf("context without --harness failed (%d): %s", code, stderr.String())
	}

	// 5. cote scan --register (no --harness)
	stdout.Reset()
	stderr.Reset()
	if code := RunScan([]string{"--register", wsRoot}, &stdout, &stderr); code != 0 {
		t.Fatalf("scan --register without --harness failed (%d): %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Registered 1 project(s)") {
		t.Fatalf("expected 1 registered project, got:\n%s", stdout.String())
	}
}

func TestEmitHelpAndBadFlag(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	var stdout bytes.Buffer
	if code := RunEmit([]string{"--help"}, strings.NewReader(""), &stdout); code != 0 {
		t.Fatalf("emit --help: expected exit 0, got %d", code)
	}
	if !strings.Contains(stdout.String(), "Usage:") || !strings.Contains(stdout.String(), "Examples:") {
		t.Fatalf("emit --help missing Usage:/Examples:: %q", stdout.String())
	}

	stdout.Reset()
	if code := RunEmit([]string{"--bad-flag"}, strings.NewReader(""), &stdout); code != 0 {
		t.Fatalf("emit --bad-flag: expected exit 0, got %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("emit --bad-flag: expected empty stdout, got %q", stdout.String())
	}
}
