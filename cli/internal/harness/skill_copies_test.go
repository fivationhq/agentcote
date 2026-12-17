package harness

import (
	"os"
	"testing"
)

// The installed skill (Codex, Antigravity) and the Claude Code plugin's skill must be the
// repository's skills/project-ops/SKILL.md, so a release never ships an older copy.
func TestSkillCopiesMatch(t *testing.T) {
	want, err := os.ReadFile("../../../skills/project-ops/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if canonicalProjectOpsSkill != string(want) {
		t.Error("cli/internal/harness/project-ops/SKILL.md differs from skills/project-ops/SKILL.md: copy it over")
	}
	plugin, err := os.ReadFile("../claudecode/plugin/skills/project-ops/SKILL.md")
	if err != nil {
		t.Fatal(err)
	}
	if string(plugin) != string(want) {
		t.Error("cli/internal/claudecode/plugin/skills/project-ops/SKILL.md differs from skills/project-ops/SKILL.md: copy it over")
	}
}
