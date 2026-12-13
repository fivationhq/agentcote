package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHarnessInstallAntigravityAndCodex(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	t.Setenv("COTE_SKILLS_DIR", skillsDir)
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))

	if IsInstalled("antigravity") {
		t.Fatal("expected antigravity skill not installed initially")
	}
	if IsInstalled("codex") {
		t.Fatal("expected codex skill not installed initially")
	}

	if err := Install("antigravity"); err != nil {
		t.Fatalf("Install(antigravity) failed: %v", err)
	}
	if !IsInstalled("antigravity") {
		t.Fatal("expected IsInstalled(antigravity) == true after Install")
	}

	skillPath := filepath.Join(skillsDir, "project-ops", "SKILL.md")
	data, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatalf("read installed SKILL.md: %v", err)
	}
	if !strings.Contains(string(data), "cote doctor --json") {
		t.Fatalf("installed SKILL.md missing cote doctor --json guidance")
	}

	// Idempotent install for codex.
	if err := Install("codex"); err != nil {
		t.Fatalf("Install(codex) failed: %v", err)
	}
	if !IsInstalled("codex") {
		t.Fatal("expected IsInstalled(codex) == true after Install")
	}
}

func TestClaudeCodeNotInstalledWhenOnlyAgentSkillExists(t *testing.T) {
	tmp := t.TempDir()
	skillsDir := filepath.Join(tmp, "skills")
	pluginsFile := filepath.Join(tmp, "installed_plugins.json")
	t.Setenv("COTE_SKILLS_DIR", skillsDir)
	t.Setenv("COTE_CLAUDE_PLUGINS_FILE", pluginsFile)

	if err := Install("antigravity"); err != nil {
		t.Fatalf("Install(antigravity) failed: %v", err)
	}
	if !IsInstalled("antigravity") {
		t.Fatal("expected IsInstalled(antigravity) == true")
	}
	if IsInstalled("claude-code") {
		t.Fatal("expected IsInstalled(claude-code) == false when only antigravity skill is installed")
	}

	if err := os.WriteFile(pluginsFile, []byte(`{"plugins":{"agentcote@agentcote-local":{"version":"1.0.0"}}}`), 0600); err != nil {
		t.Fatalf("write plugins file: %v", err)
	}
	if !IsInstalled("claude-code") {
		t.Fatal("expected IsInstalled(claude-code) == true when plugins file lists agentcote")
	}
}
