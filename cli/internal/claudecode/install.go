package claudecode

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const pluginRef = "agentcote@agentcote-local"

// Install registers the local Claude Code plugin marketplace and installs the
// monitor-only agent-hub plugin. It is idempotent; if the `claude` CLI is not
// installed, it prints the two commands instead and returns nil.
func Install() error {
	return InstallWith(defaultPluginDir(), os.Stdout, exec.LookPath, runClaude)
}

// InstallWith allows injecting paths and runners for tests.
func InstallWith(
	pluginDir string,
	out io.Writer,
	lookPath func(string) (string, error),
	runCmd func(name string, args ...string) error,
) error {
	if _, err := lookPath("claude"); err != nil {
		fmt.Fprintf(out, "claude CLI not found. Install the plugin manually once claude is available:\n")
		fmt.Fprintf(out, "  claude plugin marketplace add %s\n", pluginDir)
		fmt.Fprintf(out, "  claude plugin install %s\n", pluginRef)
		return nil
	}

	if err := runCmd("claude", "plugin", "marketplace", "add", pluginDir); err != nil {
		// Marketplace add is treated as idempotent if already registered.
		if !strings.Contains(strings.ToLower(err.Error()), "already") {
			return fmt.Errorf("marketplace add: %w", err)
		}
	}
	if err := runCmd("claude", "plugin", "install", pluginRef); err != nil {
		if !strings.Contains(strings.ToLower(err.Error()), "already") {
			return fmt.Errorf("plugin install: %w", err)
		}
	}
	return nil
}

func defaultPluginDir() string {
	if env := strings.TrimSpace(os.Getenv("COTE_CLAUDE_PLUGIN_DIR")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("HUB_CLAUDE_PLUGIN_DIR")); env != "" {
		return env
	}
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), "adapters", "claude-code", "plugin")
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	if abs, err := filepath.Abs(filepath.Join("adapters", "claude-code", "plugin")); err == nil {
		return abs
	}
	return filepath.Join("adapters", "claude-code", "plugin")
}

func runClaude(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
