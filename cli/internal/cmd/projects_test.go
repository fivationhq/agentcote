package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/secrets"
)

func TestEnrollPrintsPrefilledCodeURL(t *testing.T) {
	origPoll := enrollPollInterval
	enrollPollInterval = 10 * time.Millisecond
	defer func() { enrollPollInterval = origPoll }()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/cote/enroll/start":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"enroll_id":   "enr-url-1",
				"code":        "ABCD2345",
				"poll_secret": "poll-secret-url",
				"expires":     time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339),
			})
		case "/api/cote/enroll/poll":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "approved",
				"credentials": []map[string]any{
					{
						"workspace_id":   "ws-acme",
						"workspace_name": "Acme",
						"node_id":        "node-url-1",
						"identity":       "node-url-1@nodes.local",
						"password":       "demo-secret-pw",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {HubURL: srv.URL, ModeCap: config.ModeMonitor},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := RunEnroll([]string{"--harness", "antigravity", "--machine", "dev-mac"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunEnroll failed (%d): %s", code, stderr.String())
	}
	want := fmt.Sprintf("Approve at %s/#/enroll?code=ABCD-2345  code: ABCD-2345", srv.URL)
	if !strings.Contains(stdout.String(), want) {
		t.Fatalf("stdout %q does not contain %q", stdout.String(), want)
	}
}

func TestEnrollPrintsWorkspacesQueryParam(t *testing.T) {
	origPoll := enrollPollInterval
	enrollPollInterval = 10 * time.Millisecond
	defer func() { enrollPollInterval = origPoll }()

	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/cote/enroll/start":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"enroll_id":   "enr-ws-1",
				"code":        "WXYZ6789",
				"poll_secret": "poll-secret-ws",
				"expires":     time.Now().Add(10 * time.Minute).UTC().Format(time.RFC3339),
			})
		case "/api/cote/enroll/poll":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"status": "approved",
				"credentials": []map[string]any{
					{
						"workspace_id":   "ws-personal",
						"workspace_name": "Personal",
						"node_id":        "node-ws-1",
						"identity":       "node-ws-1@nodes.local",
						"password":       "demo-secret-pw",
					},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {HubURL: srv.URL, ModeCap: config.ModeMonitor},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := RunEnroll([]string{"--harness", "antigravity", "--workspaces", "Personal,Acme,Globex"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunEnroll failed (%d): %s", code, stderr.String())
	}
	out := stdout.String()
	wantPrefix := fmt.Sprintf("Approve at %s/#/enroll?code=WXYZ-6789&workspaces=", srv.URL)
	if !strings.Contains(out, wantPrefix) {
		t.Fatalf("stdout %q does not contain %q", out, wantPrefix)
	}
	if !strings.Contains(out, "  code: WXYZ-6789") {
		t.Fatalf("stdout %q missing '  code: WXYZ-6789'", out)
	}
}

func TestProjectsListsEnrolledWorkspaceProjects(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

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
						"id":        "p1",
						"workspace": "ws-acme",
						"key":       "github.com/acme/demo-api",
						"title":     "Demo API",
						"goal":      "Core backend",
						"status":    "P0 tests green",
						"archived":  false,
					},
					{
						"id":        "p2",
						"workspace": "ws-acme",
						"key":       "github.com/acme/demo-web",
						"title":     "Demo Web",
						"goal":      "Frontend SPA",
						"status":    "Ready for review",
						"archived":  false,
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

	var stdout, stderr bytes.Buffer
	code := RunProjects([]string{"--harness", "antigravity"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunProjects failed (%d): %s", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{"Acme", "Demo API", "P0 tests green", "Demo Web", "Ready for review"} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in projects output, got:\n%s", want, out)
		}
	}

	stdout.Reset()
	stderr.Reset()
	code = RunProjects([]string{"--harness", "antigravity", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("RunProjects --json failed (%d): %s", code, stderr.String())
	}
	var items []ProjectSummary
	if err := json.Unmarshal(stdout.Bytes(), &items); err != nil {
		t.Fatalf("unmarshal projects JSON: %v (raw=%q)", err, stdout.String())
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 projects in JSON, got %d", len(items))
	}
}
