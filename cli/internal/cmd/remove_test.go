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

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

func setupRemoveTestEnv(t *testing.T, hubURL string) (projDir string, cfgDir string) {
	t.Helper()
	cfgDir = t.TempDir()
	stateDir := t.TempDir()
	projDir = t.TempDir()

	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("XDG_STATE_HOME", stateDir)
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	origWd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWd) })

	cfg := &config.Config{
		Default: "default",
		Profiles: map[string]config.Profile{
			"default": {
				HubURL:  hubURL,
				ModeCap: config.ModeControl,
				Nodes: map[string]config.NodeRef{
					"claude-code/Acme": {
						NodeID:        "node-acme-1",
						Identity:      "node-acme@example.com",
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
	if err := secrets.Store("claude-code/node-acme-1", "demo-secret-pw"); err != nil {
		t.Fatalf("store secret: %v", err)
	}
	rulesPath := filepath.Join(config.ConfigDir(), "rules.yaml")
	if err := saveRulesFile(rulesPath, []rules.Rule{{Match: "*", Workspace: "Acme"}}); err != nil {
		t.Fatalf("save rules: %v", err)
	}
	return projDir, cfgDir
}

func TestRemoveArchivesSilencesHooksAndClearsLastSession(t *testing.T) {
	var archiveCalls int32
	var eventCalls int32
	var leaseCalls int32
	var archivedKey string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"tok-1","record":{"id":"node-acme-1"}}`))
		case "/api/cote/project/archive":
			atomic.AddInt32(&archiveCalls, 1)
			var body map[string]string
			_ = json.NewDecoder(r.Body).Decode(&body)
			archivedKey = body["key"]
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"found":true,"project_id":"proj-1","archived":true,"sessions_ended":2}`))
		case "/api/cote/event":
			atomic.AddInt32(&eventCalls, 1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		case "/api/cote/lease":
			atomic.AddInt32(&leaseCalls, 1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"messages":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	projDir, _ := setupRemoveTestEnv(t, srv.URL)
	cwd, _ := os.Getwd()
	key, _ := projectkey.Key(cwd)
	if err := RecordLastSession(key, "sess-123"); err != nil {
		t.Fatalf("RecordLastSession: %v", err)
	}

	// Dry run should make zero HTTP calls and zero file changes
	var dryOut, dryErr bytes.Buffer
	if code := RunRemove([]string{"--dry-run"}, &dryOut, &dryErr); code != 0 {
		t.Fatalf("dry-run failed: code=%d err=%s", code, dryErr.String())
	}
	if atomic.LoadInt32(&archiveCalls) != 0 {
		t.Fatalf("expected 0 archive calls on dry-run, got %d", archiveCalls)
	}
	if !strings.Contains(dryOut.String(), "Dry run") {
		t.Fatalf("expected Dry run output, got %q", dryOut.String())
	}

	// Real remove
	var out, errBuf bytes.Buffer
	if code := RunRemove(nil, &out, &errBuf); code != 0 {
		t.Fatalf("RunRemove failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	if atomic.LoadInt32(&archiveCalls) != 1 {
		t.Fatalf("expected 1 archive call, got %d", archiveCalls)
	}
	if archivedKey != key {
		t.Fatalf("expected archived key %q, got %q", key, archivedKey)
	}
	if !strings.Contains(out.String(), "Archived") || !strings.Contains(out.String(), "ignore") {
		t.Fatalf("unexpected remove output: %q", out.String())
	}
	if got := ReadLastSession(key); got != "" {
		t.Fatalf("expected last-session cleared, got %q", got)
	}

	// rules.yaml now resolves current dir to StatusIgnore
	loaded, err := rules.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	if _, status := rules.ResolveDetailed(loaded, cwd, ""); status != rules.StatusIgnore {
		t.Fatalf("expected StatusIgnore after remove, got %q (rules=%+v)", status, loaded)
	}

	// Subsequent emit & stop-hook inbox must make ZERO HTTP calls
	var emitOut bytes.Buffer
	if code := RunEmit([]string{"--harness", "claude-code", "--type", "status", "--session-id", "s1", "--payload-json", `{"text":"hi"}`}, strings.NewReader(""), &emitOut); code != 0 {
		t.Fatalf("emit returned %d", code)
	}
	var inboxOut, inboxErr bytes.Buffer
	if code := RunInbox([]string{"--harness", "claude-code", "--from-stop-hook"}, strings.NewReader(`{"session_id":"s1"}`), &inboxOut, &inboxErr); code != 0 {
		t.Fatalf("inbox returned %d", code)
	}
	if atomic.LoadInt32(&eventCalls) != 0 || atomic.LoadInt32(&leaseCalls) != 0 {
		t.Fatalf("expected 0 event/lease calls after remove, got events=%d leases=%d", eventCalls, leaseCalls)
	}

	// Local-disable mode writes .cote-disable
	var ldOut, ldErr bytes.Buffer
	if code := RunRemove([]string{"--local-disable"}, &ldOut, &ldErr); code != 0 {
		t.Fatalf("RunRemove --local-disable failed: code=%d err=%s", code, ldErr.String())
	}
	if _, err := os.Stat(filepath.Join(projDir, ".cote-disable")); err != nil {
		t.Fatalf("expected .cote-disable file created: %v", err)
	}
}
