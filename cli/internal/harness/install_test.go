package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHarnessInstallAntigravityAndCodex(t *testing.T) {
	skillsDir := filepath.Join(t.TempDir(), "skills")
	t.Setenv("AGENT_HUB_SKILLS_DIR", skillsDir)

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
	if !strings.Contains(string(data), "hub doctor --json") {
		t.Fatalf("installed SKILL.md missing hub doctor --json guidance")
	}

	// Idempotent install for codex.
	if err := Install("codex"); err != nil {
		t.Fatalf("Install(codex) failed: %v", err)
	}
	if !IsInstalled("codex") {
		t.Fatal("expected IsInstalled(codex) == true after Install")
	}
}
