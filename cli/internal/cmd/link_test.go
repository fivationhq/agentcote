package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
)

func TestRunLinkAndRejectTraversal(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	parent := t.TempDir()
	nested := filepath.Join(parent, "handoff", "agent-hub")
	if err := os.MkdirAll(nested, 0755); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}

	origDir, _ := os.Getwd()
	t.Cleanup(func() { _ = os.Chdir(origDir) })
	if err := os.Chdir(parent); err != nil {
		t.Fatalf("chdir: %v", err)
	}

	var out, errBuf bytes.Buffer
	if code := RunLink([]string{"../outside"}, &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit for traversal, got 0 (out=%q)", out.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := RunLink([]string{"handoff/agent-hub"}, &out, &errBuf); code != 0 {
		t.Fatalf("RunLink failed: code=%d out=%q err=%q", code, out.String(), errBuf.String())
	}
	data, err := os.ReadFile(filepath.Join(parent, projectkey.AnchorFile))
	if err != nil {
		t.Fatalf("read .cote.yaml: %v", err)
	}
	if strings.TrimSpace(string(data)) != "root: handoff/agent-hub" {
		t.Fatalf(".cote.yaml = %q, want root: handoff/agent-hub", string(data))
	}
	if !strings.Contains(out.String(), "Linked") {
		t.Fatalf("expected Linked message, got %q", out.String())
	}
}

func TestRecentEmitErrors(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	now := time.Now().UTC()
	oldTs := now.Add(-48 * time.Hour).Format(time.RFC3339)
	newTs1 := now.Add(-10 * time.Minute).Format(time.RFC3339)
	newTs2 := now.Add(-2 * time.Minute).Format(time.RFC3339)
	logContent := strings.Join([]string{
		oldTs + " old error should be ignored",
		newTs1 + " not enrolled for workspace (rules returned no workspace for /tmp/a)",
		newTs2 + " not enrolled for workspace (rules returned no workspace for /tmp/b)",
	}, "\n") + "\n"

	dir := config.StateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatalf("mkdir state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "emit-errors.log"), []byte(logContent), 0600); err != nil {
		t.Fatalf("write log: %v", err)
	}

	count, latest := recentEmitErrors(24 * time.Hour)
	if count != 2 {
		t.Fatalf("count = %d, want 2", count)
	}
	if !strings.Contains(latest, "/tmp/b") {
		t.Fatalf("latest = %q, want /tmp/b", latest)
	}
}

func TestAutoSaveRuleHelper(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out, errBuf bytes.Buffer
	if code := RunRules([]string{"init", "--workspace", "ask"}, &out, &errBuf); code != 0 {
		t.Fatalf("rules init: %d %s", code, errBuf.String())
	}
	if code := runRulesAdd([]string{"--match", "github.com/acme/demo", "--workspace", "Acme"}, &out, &errBuf); code != 0 {
		t.Fatalf("rules add: %d %s", code, errBuf.String())
	}
	loaded, err := rules.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	ws, status, _ := rules.ResolveMatch(loaded, "/tmp/any", "github.com/acme/demo")
	if status != rules.StatusMatched || ws != "Acme" {
		t.Fatalf("got (%q, %q), want (Acme, matched)", ws, status)
	}
}
