package claudecode

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A release install has only the cote binary, so the plugin must come from
// the binary itself, not from a repository checkout.
func TestExtractPluginWritesBundledPlugin(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "claude-plugin")
	if err := ExtractPlugin(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{
		".claude-plugin/marketplace.json",
		".claude-plugin/plugin.json",
		"hooks/hooks.json",
		"skills/project-ops/SKILL.md",
	} {
		b, err := os.ReadFile(filepath.Join(dir, f))
		if err != nil || len(b) == 0 {
			t.Fatalf("%s missing or empty: %v", f, err)
		}
	}
	hooks, _ := os.ReadFile(filepath.Join(dir, "hooks", "hooks.json"))
	if !strings.Contains(string(hooks), "cote emit --harness claude-code --from-hook") {
		t.Fatal("hooks.json does not call cote emit")
	}

	// Re-extracting over an old copy refreshes it (upgrades) without error.
	stale := filepath.Join(dir, "hooks", "hooks.json")
	if err := os.WriteFile(stale, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ExtractPlugin(dir); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(stale); string(b) == "old" {
		t.Fatal("stale plugin file was not refreshed")
	}
}

func TestInstallRegistersExtractedDir(t *testing.T) {
	dir := t.TempDir()
	var calls []string
	run := func(name string, args ...string) error {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil
	}
	look := func(string) (string, error) { return "/bin/claude", nil }
	if err := InstallWith(dir, &bytes.Buffer{}, look, run); err != nil {
		t.Fatal(err)
	}
	want := []string{"claude plugin marketplace add " + dir, "claude plugin install " + pluginRef}
	if strings.Join(calls, "|") != strings.Join(want, "|") {
		t.Fatalf("calls = %q, want %q", calls, want)
	}
}
