package cmd

import (
	"bytes"
	"encoding/base64"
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
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/secrets"
)

func makeCmdTestJWT(nodeID string) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(map[string]any{"exp": time.Now().Add(time.Hour).Unix(), "id": nodeID})
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".sig"
}

func setupMultiWorkspaceEnv(t *testing.T, hubURL, rulesYAML string) string {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	if err := secrets.Store("claude-code/node-acme", "pw-acme"); err != nil {
		t.Fatalf("store acme secret: %v", err)
	}
	if err := secrets.Store("claude-code/node-personal", "pw-personal"); err != nil {
		t.Fatalf("store personal secret: %v", err)
	}

	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {
				HubURL:  hubURL,
				ModeCap: config.ModeMonitor,
				Nodes: map[string]config.NodeRef{
					"claude-code/ws-acme": {
						NodeID:        "node-acme",
						Identity:      "node-acme@nodes.local",
						WorkspaceID:   "ws-acme",
						WorkspaceName: "Acme",
					},
					"claude-code/ws-personal": {
						NodeID:        "node-personal",
						Identity:      "node-personal@nodes.local",
						WorkspaceID:   "ws-personal",
						WorkspaceName: "Personal",
					},
				},
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if err := os.WriteFile(filepath.Join(config.ConfigDir(), "rules.yaml"), []byte(rulesYAML), 0600); err != nil {
		t.Fatalf("write rules: %v", err)
	}

	projDir := filepath.Join(tmp, "demo-notes")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatalf("mkdir proj: %v", err)
	}
	return projDir
}

func TestAddAsksWhenRuleSaysAsk(t *testing.T) {
	var authedIdentity string
	var gotProject coteclient.Project

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			authedIdentity = req["identity"]
			nodeID := "node-acme"
			if strings.Contains(authedIdentity, "personal") {
				nodeID = "node-personal"
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT(nodeID),
				"record": map[string]any{"id": nodeID},
			})
		case "/api/cote/project":
			_ = json.NewDecoder(r.Body).Decode(&gotProject)
			_ = json.NewEncoder(w).Encode(map[string]any{"project_id": "proj-1"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	projDir := setupMultiWorkspaceEnv(t, srv.URL, "- match: \"*\"\n  workspace: ask\n")
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout, stderr bytes.Buffer
	code := runAddWithIO(
		[]string{"--title", "Demo Notes", "--goal", "Track project notes", "--status", "Initial setup"},
		strings.NewReader("2\n"),
		true,
		&stdout,
		&stderr,
	)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr=%q", code, stderr.String())
	}
	if authedIdentity != "node-personal@nodes.local" {
		t.Fatalf("expected Personal node auth, got %q", authedIdentity)
	}
	if gotProject.Title != "Demo Notes" || gotProject.Goal != "Track project notes" || gotProject.Status != "Initial setup" {
		t.Fatalf("unexpected upserted project: %+v", gotProject)
	}
	wantLine := `✓ Project "Demo Notes" → workspace Personal`
	if !strings.Contains(stdout.String(), wantLine) {
		t.Fatalf("stdout %q does not contain %q", stdout.String(), wantLine)
	}
}

func TestAddNoTTYFailsClearly(t *testing.T) {
	projDir := setupMultiWorkspaceEnv(t, "http://127.0.0.1:1", "- match: \"*\"\n  workspace: ask\n")
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout, stderr bytes.Buffer
	code := runAddWithIO(
		[]string{"--title", "Demo Notes", "--goal", "Track notes", "--status", "Init"},
		strings.NewReader(""),
		false,
		&stdout,
		&stderr,
	)
	if code == 0 {
		t.Fatal("expected non-zero exit when non-TTY and rule resolves ask")
	}
	if !strings.Contains(stderr.String(), "rules.yaml") {
		t.Fatalf("expected stderr to name rules.yaml, got %q", stderr.String())
	}
}

func TestAddWorkspaceFlagOverridesRules(t *testing.T) {
	var authedIdentity string
	var gotProject coteclient.Project

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			authedIdentity = req["identity"]
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-acme"),
				"record": map[string]any{"id": "node-acme"},
			})
		case "/api/cote/project":
			_ = json.NewDecoder(r.Body).Decode(&gotProject)
			_ = json.NewEncoder(w).Encode(map[string]any{"project_id": "proj-override"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	projDir := setupMultiWorkspaceEnv(t, srv.URL, "- match: \"*\"\n  workspace: ask\n")
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout, stderr bytes.Buffer
	code := runAddWithIO(
		[]string{"--workspace", "Acme", "--title", "Demo", "--goal", "Override goal", "--status", "Ready"},
		strings.NewReader(""),
		false, // non-TTY must still succeed when --workspace is passed
		&stdout,
		&stderr,
	)
	if code != 0 {
		t.Fatalf("expected exit 0 with --workspace flag, got %d; stderr=%q", code, stderr.String())
	}
	if authedIdentity != "node-acme@nodes.local" {
		t.Fatalf("expected Acme node auth, got %q", authedIdentity)
	}
	if gotProject.Title != "Demo" {
		t.Fatalf("unexpected project title: %+v", gotProject)
	}
}

func TestHubStatusUpdatesLastStatus(t *testing.T) {
	var gotEvent coteclient.Event

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-acme"),
				"record": map[string]any{"id": "node-acme"},
			})
		case "/api/cote/event":
			_ = json.NewDecoder(r.Body).Decode(&gotEvent)
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	projDir := setupMultiWorkspaceEnv(t, srv.URL, "- match: \"*\"\n  workspace: Acme\n")
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	key, err := projectkey.Key(projDir)
	if err != nil {
		t.Fatalf("projectkey.Key: %v", err)
	}
	if err := RecordLastSession(key, "sess-status-1"); err != nil {
		t.Fatalf("RecordLastSession: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := RunStatus([]string{"working on tests"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d; stderr=%q", code, stderr.String())
	}
	if gotEvent.Type != "status" {
		t.Fatalf("expected event type status, got %q", gotEvent.Type)
	}
	if gotEvent.HarnessSessionID != "sess-status-1" {
		t.Fatalf("expected session_id sess-status-1, got %q", gotEvent.HarnessSessionID)
	}
	if text, _ := gotEvent.Payload["text"].(string); text != "working on tests" {
		t.Fatalf("expected payload.text 'working on tests', got %q", text)
	}

	lastStatusPath := filepath.Join(config.StateDir(), "last-status-sess-status-1")
	info, err := os.Stat(lastStatusPath)
	if err != nil {
		t.Fatalf("stat last-status file: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected last-status mode 0600, got %04o", perm)
	}
}
