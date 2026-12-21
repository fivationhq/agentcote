package cmd

import (
	"os"
	"testing"

	"agentcote/cli/internal/config"
)

// The tests may themselves run inside a harness.
func TestMain(m *testing.M) {
	_ = os.Unsetenv("CLAUDE_CODE_SESSION_ID")
	_ = os.Unsetenv("CODEX_THREAD_ID")
	os.Exit(m.Run())
}

func TestCommandsBelongToTheirOwnSession(t *testing.T) {
	const key = "github.com/example-org/demo-api"
	both := &config.Profile{Nodes: map[string]config.NodeRef{
		"claude-code/Acme": {WorkspaceName: "Acme"},
		"codex/Acme":       {WorkspaceName: "Acme"},
	}}
	claudeOnly := &config.Profile{Nodes: map[string]config.NodeRef{"claude-code/Acme": {WorkspaceName: "Acme"}}}
	cases := map[string]struct {
		profile                 *config.Profile
		flag, claude, codex     string
		wantHarness, wantSessID string
	}{
		"Claude Code":                      {both, "", "claude-1", "", "claude-code", "claude-1"},
		"Codex":                            {both, "", "", "codex-1", "codex", "codex-1"},
		"Codex started by Claude Code":     {both, "", "claude-1", "codex-1", "codex", "codex-1"},
		"the same, but Codex isn't set up": {claudeOnly, "", "claude-1", "codex-1", "claude-code", "claude-1"},
		"a plain terminal":                 {both, "", "", "", "claude-code", "last-one"},
		"--harness wins":                   {both, "claude-code", "claude-1", "codex-1", "claude-code", "claude-1"},
		"headless Codex":                   {nil, "", "", "codex-1", "codex", "codex-1"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			t.Setenv("CLAUDE_CODE_SESSION_ID", tc.claude)
			t.Setenv("CODEX_THREAD_ID", tc.codex)
			if err := RecordLastSession(key, "last-one"); err != nil {
				t.Fatal(err)
			}
			h := resolveHarness(tc.profile, tc.flag, "Acme")
			if h != tc.wantHarness {
				t.Errorf("harness %q, want %q", h, tc.wantHarness)
			}
			if got := currentSession(key, h); got != tc.wantSessID {
				t.Errorf("session %q, want %q", got, tc.wantSessID)
			}
		})
	}
}
