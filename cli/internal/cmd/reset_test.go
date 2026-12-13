package cmd

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/secrets"
)

func setupResetFixture(t *testing.T) (cfgDir, stateDir, skillsDir, pluginDir string) {
	t.Helper()
	root := t.TempDir()
	xdgConfig := filepath.Join(root, "xdg-config")
	xdgState := filepath.Join(root, "xdg-state")
	skillsDir = filepath.Join(root, "skills")
	pluginDir = filepath.Join(root, "claude-plugin")

	t.Setenv("XDG_CONFIG_HOME", xdgConfig)
	t.Setenv("XDG_STATE_HOME", xdgState)
	t.Setenv("COTE_SECRETS_BACKEND", "file")
	t.Setenv("COTE_SKILLS_DIR", skillsDir)
	t.Setenv("COTE_CLAUDE_PLUGIN_DIR", pluginDir)
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(root, "hooks.json"))

	cfgDir = config.ConfigDir()
	stateDir = config.StateDir()

	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatalf("mkdir cfgDir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(skillsDir, "project-ops"), 0o755); err != nil {
		t.Fatalf("mkdir skills: %v", err)
	}
	if err := os.WriteFile(filepath.Join(skillsDir, "project-ops", "SKILL.md"), []byte("# skill\n"), 0o644); err != nil {
		t.Fatalf("write skill: %v", err)
	}
	if err := os.MkdirAll(pluginDir, 0o755); err != nil {
		t.Fatalf("mkdir pluginDir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, "plugin.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write plugin.json: %v", err)
	}

	cfg := &config.Config{
		Default: "local",
		Profiles: map[string]config.Profile{
			"local": {
				HubURL:  "http://127.0.0.1:8090",
				ModeCap: config.ModeMonitor,
				Nodes: map[string]config.NodeRef{
					"claude-code/Personal": {
						NodeID:        "node-local-1",
						Identity:      "n_local1@nodes.agentcote.local",
						WorkspaceID:   "ws1",
						WorkspaceName: "Personal",
					},
				},
			},
			"fly": {
				HubURL:  "https://cote.example.com",
				ModeCap: config.ModeMonitor,
				Nodes: map[string]config.NodeRef{
					"antigravity/Acme": {
						NodeID:        "node-fly-1",
						Identity:      "n_fly1@nodes.agentcote.local",
						WorkspaceID:   "ws2",
						WorkspaceName: "Acme",
					},
				},
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if err := secrets.Store("claude-code/node-local-1", "pw-local"); err != nil {
		t.Fatalf("store local secret: %v", err)
	}
	if err := secrets.Store("antigravity/node-fly-1", "pw-fly"); err != nil {
		t.Fatalf("store fly secret: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "rules.yaml"), []byte("- match: \"*\"\n  workspace: Personal\n"), 0o600); err != nil {
		t.Fatalf("write rules: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "private-terms.txt"), []byte("demo-secret-term\n"), 0o600); err != nil {
		t.Fatalf("write private-terms: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "last-session-abc"), []byte("sess-1\n"), 0o600); err != nil {
		t.Fatalf("write state file: %v", err)
	}
	return cfgDir, stateDir, skillsDir, pluginDir
}

func TestResetDryRunLeavesFilesIntact(t *testing.T) {
	cfgDir, stateDir, _, _ := setupResetFixture(t)
	var out, errBuf bytes.Buffer
	code := runResetWithIO([]string{"--dry-run"}, strings.NewReader(""), false, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "config.json") || !strings.Contains(out.String(), "rules.yaml") {
		t.Fatalf("expected dry-run output to list config.json and rules.yaml, got:\n%s", out.String())
	}
	for _, p := range []string{
		filepath.Join(cfgDir, "config.json"),
		filepath.Join(cfgDir, "rules.yaml"),
		filepath.Join(cfgDir, "secrets.json"),
		filepath.Join(cfgDir, "private-terms.txt"),
		filepath.Join(stateDir, "last-session-abc"),
	} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("expected %s to remain after --dry-run: %v", p, err)
		}
	}
}

func TestResetNonInteractiveRequiresYes(t *testing.T) {
	cfgDir, _, _, _ := setupResetFixture(t)
	var out, errBuf bytes.Buffer
	code := runResetWithIO(nil, strings.NewReader(""), false, &out, &errBuf)
	if code != 2 {
		t.Fatalf("expected exit 2 without --yes in non-TTY, got %d (stderr=%s)", code, errBuf.String())
	}
	if !strings.Contains(errBuf.String(), "--yes") {
		t.Fatalf("expected stderr hint mentioning --yes, got: %s", errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "config.json")); err != nil {
		t.Fatalf("expected config.json to remain untouched: %v", err)
	}
}

func TestResetFullPreservesPrivateTerms(t *testing.T) {
	cfgDir, stateDir, skillsDir, _ := setupResetFixture(t)
	var out, errBuf bytes.Buffer
	code := runResetWithIO([]string{"--yes"}, strings.NewReader(""), false, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	for _, gone := range []string{
		filepath.Join(cfgDir, "config.json"),
		filepath.Join(cfgDir, "rules.yaml"),
		filepath.Join(cfgDir, "secrets.json"),
		stateDir,
	} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("expected %s to be deleted, stat err=%v", gone, err)
		}
	}
	// private-terms.txt MUST be preserved!
	if _, err := os.Stat(filepath.Join(cfgDir, "private-terms.txt")); err != nil {
		t.Fatalf("expected private-terms.txt to be preserved: %v", err)
	}
	// Skills preserved unless --skills passed
	if _, err := os.Stat(filepath.Join(skillsDir, "project-ops", "SKILL.md")); err != nil {
		t.Fatalf("expected project-ops skill to remain without --skills: %v", err)
	}
}

func TestResetKeepRules(t *testing.T) {
	cfgDir, _, _, _ := setupResetFixture(t)
	var out, errBuf bytes.Buffer
	code := runResetWithIO([]string{"--keep-rules", "--yes"}, strings.NewReader(""), false, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "rules.yaml")); err != nil {
		t.Fatalf("expected rules.yaml to be preserved with --keep-rules: %v", err)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("expected config.json to be deleted")
	}
}

func TestResetSingleProfile(t *testing.T) {
	cfgDir, _, _, _ := setupResetFixture(t)
	var out, errBuf bytes.Buffer
	code := runResetWithIO([]string{"--profile", "local", "--yes"}, strings.NewReader(""), false, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	if _, ok := cfg.Profiles["local"]; ok {
		t.Fatalf("expected profile 'local' to be removed")
	}
	if _, ok := cfg.Profiles["fly"]; !ok {
		t.Fatalf("expected profile 'fly' to remain")
	}
	if cfg.Default != "fly" {
		t.Fatalf("expected Default to switch to 'fly', got %q", cfg.Default)
	}
	if _, err := secrets.Load("claude-code/node-local-1"); err == nil {
		t.Fatalf("expected local node secret to be deleted")
	}
	if pw, err := secrets.Load("antigravity/node-fly-1"); err != nil || pw != "pw-fly" {
		t.Fatalf("expected fly node secret to remain, got %q err=%v", pw, err)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "rules.yaml")); err != nil {
		t.Fatalf("expected rules.yaml to remain on single-profile reset: %v", err)
	}
}

func TestResetWithSkills(t *testing.T) {
	_, _, skillsDir, pluginDir := setupResetFixture(t)
	// Point PATH to empty dir so uninstall does not call real claude binary during unit test.
	t.Setenv("PATH", t.TempDir())
	var out, errBuf bytes.Buffer
	code := runResetWithIO([]string{"--skills", "--yes"}, strings.NewReader(""), false, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0, got %d (stderr=%s)", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(skillsDir, "project-ops")); !os.IsNotExist(err) {
		t.Fatalf("expected skills project-ops to be removed, err=%v", err)
	}
	if _, err := os.Stat(pluginDir); !os.IsNotExist(err) {
		t.Fatalf("expected pluginDir to be removed, err=%v", err)
	}
}

func TestResetInteractiveConfirm(t *testing.T) {
	cfgDir, _, _, _ := setupResetFixture(t)
	var out, errBuf bytes.Buffer

	// "n" aborts
	code := runResetWithIO(nil, strings.NewReader("n\n"), true, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 on abort, got %d", code)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "config.json")); err != nil {
		t.Fatalf("expected config.json to remain after abort: %v", err)
	}

	// "y" proceeds
	out.Reset()
	errBuf.Reset()
	code = runResetWithIO(nil, strings.NewReader("y\n"), true, &out, &errBuf)
	if code != 0 {
		t.Fatalf("expected exit 0 on confirm, got %d (stderr=%s)", code, errBuf.String())
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "config.json")); !os.IsNotExist(err) {
		t.Fatalf("expected config.json to be deleted after confirm")
	}
}
