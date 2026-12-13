package cmd

import (
	"bytes"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/secrets"
)

func setupEmitEnv(t *testing.T, hubURL, rulesYAML string, enrolled bool) (projDir string) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	nodes := map[string]config.NodeRef{}
	if enrolled {
		nodes["claude-code/ws-acme"] = config.NodeRef{
			NodeID:        "node-acme",
			Identity:      "node-acme@nodes.local",
			WorkspaceID:   "ws-acme",
			WorkspaceName: "Acme",
		}
		if err := secrets.Store("claude-code/node-acme", "demo-secret-password"); err != nil {
			t.Fatalf("store secret: %v", err)
		}
	}

	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {
				HubURL:  hubURL,
				ModeCap: config.ModeMonitor,
				Nodes:   nodes,
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}

	rulesPath := filepath.Join(config.ConfigDir(), "rules.yaml")
	if err := os.WriteFile(rulesPath, []byte(rulesYAML), 0600); err != nil {
		t.Fatalf("write rules: %v", err)
	}

	projDir = filepath.Join(tmp, "demo-project")
	if err := os.MkdirAll(projDir, 0755); err != nil {
		t.Fatalf("mkdir proj: %v", err)
	}
	return projDir
}

func TestEmitHubDownReturnsFast(t *testing.T) {
	// Case 1: closed port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	closedAddr := ln.Addr().String()
	_ = ln.Close()

	projDir := setupEmitEnv(t, "http://"+closedAddr, "- match: \"*\"\n  workspace: Acme\n", true)
	origWD, _ := os.Getwd()
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	var stdout bytes.Buffer
	start := time.Now()
	code := RunEmit([]string{"--harness", "claude-code", "--type", "session.start", "--session-id", "sess-1"}, strings.NewReader(""), &stdout)
	elapsed := time.Since(start)

	if code != 0 {
		t.Fatalf("closed port: expected exit 0, got %d", code)
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("closed port: emit took too long: %v", elapsed)
	}
	if stdout.Len() != 0 {
		t.Fatalf("closed port: expected empty stdout, got %q", stdout.String())
	}
	logBytes, err := os.ReadFile(filepath.Join(config.StateDir(), "emit-errors.log"))
	if err != nil || len(bytes.TrimSpace(logBytes)) == 0 {
		t.Fatalf("closed port: expected error logged in emit-errors.log, err=%v content=%q", err, string(logBytes))
	}

	// Case 2: server that sleeps 10 seconds.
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

	projDir2 := setupEmitEnv(t, srv.URL, "- match: \"*\"\n  workspace: Acme\n", true)
	if err := os.Chdir(projDir2); err != nil {
		t.Fatalf("chdir2: %v", err)
	}

	stdout.Reset()
	start = time.Now()
	code = RunEmit([]string{"--harness", "claude-code", "--type", "session.start", "--session-id", "sess-2"}, strings.NewReader(""), &stdout)
	elapsed = time.Since(start)

	if code != 0 {
		t.Fatalf("slow server: expected exit 0, got %d", code)
	}
	if elapsed >= 3*time.Second {
		t.Fatalf("slow server: emit took too long: %v", elapsed)
	}
	if stdout.Len() != 0 {
		t.Fatalf("slow server: expected empty stdout, got %q", stdout.String())
	}
	logBytes, err = os.ReadFile(filepath.Join(config.StateDir(), "emit-errors.log"))
	if err != nil || len(bytes.TrimSpace(logBytes)) == 0 {
		t.Fatalf("slow server: expected error logged in emit-errors.log, err=%v content=%q", err, string(logBytes))
	}
}

func TestEmitUnknownWorkspaceIsNoop(t *testing.T) {
	origWD, _ := os.Getwd()
	defer func() { _ = os.Chdir(origWD) }()

	// Case 1: rules resolve "ask".
	projDir := setupEmitEnv(t, "http://127.0.0.1:1", "- match: \"*\"\n  workspace: ask\n", true)
	if err := os.Chdir(projDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	var stdout bytes.Buffer
	code := RunEmit([]string{"--harness", "claude-code", "--type", "session.start", "--session-id", "sess-ask"}, strings.NewReader(""), &stdout)
	if code != 0 {
		t.Fatalf("ask rule: expected exit 0, got %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("ask rule: expected empty stdout, got %q", stdout.String())
	}
	logBytes, err := os.ReadFile(filepath.Join(config.StateDir(), "emit-errors.log"))
	if err != nil {
		t.Fatalf("read emit-errors.log: %v", err)
	}
	if !strings.Contains(string(logBytes), "not enrolled for workspace") {
		t.Fatalf("ask rule: expected 'not enrolled for workspace' in log, got %q", string(logBytes))
	}

	// Case 2: rules resolve "Globex", but only "Acme" is enrolled.
	projDir2 := setupEmitEnv(t, "http://127.0.0.1:1", "- match: \"*\"\n  workspace: Globex\n", true)
	if err := os.Chdir(projDir2); err != nil {
		t.Fatalf("chdir2: %v", err)
	}

	stdout.Reset()
	code = RunEmit([]string{"--harness", "claude-code", "--type", "session.start", "--session-id", "sess-globex"}, strings.NewReader(""), &stdout)
	if code != 0 {
		t.Fatalf("unenrolled ws: expected exit 0, got %d", code)
	}
	if stdout.Len() != 0 {
		t.Fatalf("unenrolled ws: expected empty stdout, got %q", stdout.String())
	}
	logBytes, err = os.ReadFile(filepath.Join(config.StateDir(), "emit-errors.log"))
	if err != nil {
		t.Fatalf("read emit-errors.log: %v", err)
	}
	if !strings.Contains(string(logBytes), "not enrolled for workspace") {
		t.Fatalf("unenrolled ws: expected 'not enrolled for workspace' in log, got %q", string(logBytes))
	}
}
