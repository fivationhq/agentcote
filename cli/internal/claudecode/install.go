package claudecode

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"agentcote/cli/internal/config"
)

const pluginRef = "agentcote@agentcote-local"

// The plugin ships inside the binary, so release installs (Homebrew, the
// install scripts) work without a repository checkout.
//
//go:embed all:plugin
var pluginFS embed.FS

// Install registers the local Claude Code plugin marketplace and installs the
// monitor-only agentcote plugin. It is idempotent; if the `claude` CLI is not
// installed, it prints the two commands instead and returns nil.
func Install() error {
	dir := strings.TrimSpace(os.Getenv("COTE_CLAUDE_PLUGIN_DIR"))
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("HUB_CLAUDE_PLUGIN_DIR"))
	}
	if dir == "" {
		dir = filepath.Join(config.ConfigDir(), "claude-plugin")
		if err := ExtractPlugin(dir); err != nil {
			return fmt.Errorf("extract plugin: %w", err)
		}
	}
	return InstallWith(dir, os.Stdout, exec.LookPath, runClaude)
}

// ExtractPlugin writes the bundled plugin to dir, overwriting older copies.
func ExtractPlugin(dir string) error {
	sub, err := fs.Sub(pluginFS, "plugin")
	if err != nil {
		return err
	}
	return fs.WalkDir(sub, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(dir, filepath.FromSlash(path))
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := fs.ReadFile(sub, path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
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

// Uninstall removes the extracted Claude Code plugin directory and, when the
// `claude` CLI is on PATH, uninstalls the monitor-only agentcote plugin.
func Uninstall() error {
	dir := strings.TrimSpace(os.Getenv("COTE_CLAUDE_PLUGIN_DIR"))
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("HUB_CLAUDE_PLUGIN_DIR"))
	}
	if dir == "" {
		dir = filepath.Join(config.ConfigDir(), "claude-plugin")
	}
	return UninstallWith(dir, os.Stdout, exec.LookPath, runClaude)
}

// UninstallWith allows injecting paths and runners for tests.
func UninstallWith(
	pluginDir string,
	out io.Writer,
	lookPath func(string) (string, error),
	runCmd func(name string, args ...string) error,
) error {
	if pluginDir != "" {
		if err := os.RemoveAll(pluginDir); err != nil {
			return fmt.Errorf("remove plugin dir: %w", err)
		}
	}
	if _, err := lookPath("claude"); err != nil {
		return nil
	}
	if err := runCmd("claude", "plugin", "uninstall", pluginRef); err != nil {
		low := strings.ToLower(err.Error())
		if !strings.Contains(low, "not installed") && !strings.Contains(low, "not found") {
			return fmt.Errorf("plugin uninstall: %w", err)
		}
	}
	return nil
}

// Disable disables the Claude Code agentcote plugin without uninstalling its
// extracted marketplace files. Safe when `claude` is not installed.
func Disable() error {
	return DisableWith(os.Stdout, exec.LookPath, runClaude)
}

// DisableWith allows injecting runners for tests.
func DisableWith(
	out io.Writer,
	lookPath func(string) (string, error),
	runCmd func(name string, args ...string) error,
) error {
	if _, err := lookPath("claude"); err != nil {
		fmt.Fprintf(out, "claude CLI not found. Disable the plugin manually once claude is available:\n")
		fmt.Fprintf(out, "  claude plugin disable %s\n", pluginRef)
		return nil
	}
	if err := runCmd("claude", "plugin", "disable", pluginRef); err != nil {
		low := strings.ToLower(err.Error())
		if !strings.Contains(low, "not installed") && !strings.Contains(low, "not found") && !strings.Contains(low, "already disabled") {
			return fmt.Errorf("plugin disable: %w", err)
		}
	}
	return nil
}

func runClaude(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}
