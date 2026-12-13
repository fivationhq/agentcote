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

	"agentcote/cli/internal/antigravity"
	"agentcote/cli/internal/claudecode"
	"agentcote/cli/internal/config"
	"agentcote/cli/internal/secrets"
)

func TestHookTestClaudeCodeAndAntigravityTwoWay(t *testing.T) {
	cfgHome := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_SECRETS_BACKEND", "file")
	t.Setenv("COTE_SKILLS_DIR", t.TempDir())
	agyHooks := filepath.Join(t.TempDir(), "hooks.json")
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", agyHooks)
	t.Setenv("COTE_CLAUDE_PLUGINS_FILE", filepath.Join(t.TempDir(), "installed_plugins.json"))
	t.Setenv("COTE_CLAUDE_PLUGIN_DIR", "")

	// Extract bundled Claude plugin (which has asyncRewake: true) and install Antigravity hooks.
	pluginDir := filepath.Join(config.ConfigDir(), "claude-plugin")
	if err := claudecode.ExtractPlugin(pluginDir); err != nil {
		t.Fatalf("extract claude plugin: %v", err)
	}
	if err := antigravity.Install(); err != nil {
		t.Fatalf("install antigravity hooks: %v", err)
	}

	var seenMode, seenVer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMode = r.Header.Get("X-Cote-Mode")
		seenVer = r.Header.Get("X-Cote-Version")
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"fake-node-jwt","record":{"id":"node1"}}`))
		case "/api/cote/me":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"node_id":"node1","workspace":"ws1","workspace_name":"Personal"}`))
		case "/api/cote/lease":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"session_id":"s1","lease_gen":"g1","messages":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	origVer := CLIVersion
	CLIVersion = "v1.2.3-test"
	defer func() { CLIVersion = origVer }()

	cfg := &config.Config{
		Default: "default",
		Profiles: map[string]config.Profile{
			"default": {
				HubURL:  srv.URL,
				ModeCap: config.ModeControl,
				Nodes: map[string]config.NodeRef{
					"claude-code/node1": {NodeID: "node1", Identity: "n1@local", WorkspaceID: "ws1", WorkspaceName: "Personal"},
					"antigravity/node2": {NodeID: "node2", Identity: "n2@local", WorkspaceID: "ws1", WorkspaceName: "Personal"},
				},
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
	_ = secrets.Store("claude-code/node1", "pw1")
	_ = secrets.Store("antigravity/node2", "pw2")

	// 1. Claude Code --two-way --json passes
	var out, errBuf bytes.Buffer
	if code := RunHookTest([]string{"--harness", "claude-code", "--two-way", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("claude-code hook-test failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	var rep HookTestReport
	if err := json.Unmarshal(out.Bytes(), &rep); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if !rep.OK || rep.EffectiveMode != config.ModeControl {
		t.Fatalf("expected OK control report, got %+v", rep)
	}
	if seenMode != "control" || seenVer != "v1.2.3-test" {
		t.Fatalf("expected telemetry headers mode=control ver=v1.2.3-test, got mode=%q ver=%q", seenMode, seenVer)
	}

	// 2. Antigravity --two-way --json passes
	out.Reset()
	errBuf.Reset()
	if code := RunHookTest([]string{"--harness", "antigravity", "--two-way", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("antigravity hook-test failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	// 3. Monitor mode with --two-way fails with actionable next step
	p := cfg.Profiles["default"]
	p.ModeCap = config.ModeMonitor
	cfg.Profiles["default"] = p
	_ = cfg.Save()
	// Remove any rules.yaml override
	_ = os.Remove(filepath.Join(config.ConfigDir(), "rules.yaml"))

	out.Reset()
	errBuf.Reset()
	if code := RunHookTest([]string{"--harness", "claude-code", "--two-way", "--json"}, &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit for --two-way in monitor mode")
	}
	if !strings.Contains(out.String(), "cote mode set control") {
		t.Fatalf("expected actionable fix in output, got %s", out.String())
	}
}
