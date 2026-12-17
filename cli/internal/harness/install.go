package harness

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"agentcote/cli/internal/antigravity"
	"agentcote/cli/internal/claudecode"
)

// canonicalProjectOpsSkill is skills/project-ops/SKILL.md; TestSkillCopiesMatch keeps the copies in step.
//
//go:embed project-ops/SKILL.md
var canonicalProjectOpsSkill string

// SkillsDir returns $COTE_SKILLS_DIR, $AGENT_HUB_SKILLS_DIR, or ~/.agents/skills.
func SkillsDir() string {
	if env := strings.TrimSpace(os.Getenv("COTE_SKILLS_DIR")); env != "" {
		return env
	}
	if env := strings.TrimSpace(os.Getenv("AGENT_HUB_SKILLS_DIR")); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".agents", "skills")
	}
	return filepath.Join(home, ".agents", "skills")
}

// Install installs the monitor-only project-ops adapter/skill (and native hooks
// for claude-code and antigravity) for the given harness.
func Install(harnessName string) error {
	switch strings.ToLower(strings.TrimSpace(harnessName)) {
	case "antigravity":
		if err := installAgentSkill(); err != nil {
			return err
		}
		return antigravity.Install()
	case "codex":
		return installAgentSkill()
	case "claude-code":
		return claudecode.Install()
	case "all":
		if err := installAgentSkill(); err != nil {
			return err
		}
		if err := antigravity.Install(); err != nil {
			return err
		}
		return claudecode.Install()
	default:
		return fmt.Errorf("unsupported harness %q (expected antigravity, claude-code, codex, or all)", harnessName)
	}
}

// RefreshInstalled re-installs skills/hooks for every harness currently installed
// on this machine (used after `cote update`).
func RefreshInstalled() []string {
	var refreshed []string
	if agentSkillInstalled() {
		if err := installAgentSkill(); err == nil {
			refreshed = append(refreshed, "skills")
		}
	}
	if antigravity.IsInstalled() {
		if err := antigravity.Install(); err == nil {
			refreshed = append(refreshed, "antigravity")
		}
	}
	if IsInstalled("claude-code") {
		if err := claudecode.Install(); err == nil {
			refreshed = append(refreshed, "claude-code")
		}
	}
	return refreshed
}

// IsInstalled reports whether the monitor-only skill/plugin is installed for harnessName.
func IsInstalled(harnessName string) bool {
	switch strings.ToLower(strings.TrimSpace(harnessName)) {
	case "antigravity", "codex":
		return agentSkillInstalled()
	case "claude-code":
		pluginsPath := strings.TrimSpace(os.Getenv("COTE_CLAUDE_PLUGINS_FILE"))
		if pluginsPath == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return false
			}
			pluginsPath = filepath.Join(home, ".claude", "plugins", "installed_plugins.json")
		}
		data, err := os.ReadFile(pluginsPath)
		if err != nil {
			return false
		}
		return strings.Contains(string(data), "agentcote")
	default:
		return false
	}
}

func agentSkillPath() string {
	return filepath.Join(SkillsDir(), "project-ops", "SKILL.md")
}

func agentSkillInstalled() bool {
	info, err := os.Stat(agentSkillPath())
	return err == nil && !info.IsDir() && info.Size() > 0
}

func installAgentSkill() error {
	path := agentSkillPath()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(canonicalProjectOpsSkill), 0644); err != nil {
		return err
	}
	return os.Chmod(path, 0644)
}

// UninstallAll removes the shared project-ops skill directory and uninstalls
// the Antigravity and Claude Code hooks/plugins.
func UninstallAll() error {
	if err := os.RemoveAll(filepath.Join(SkillsDir(), "project-ops")); err != nil {
		return err
	}
	if err := antigravity.Uninstall(); err != nil {
		return err
	}
	return claudecode.Uninstall()
}

// Disable disables the monitor-only plugin/skill for the given harness
// ("antigravity", "codex", "claude-code", or "all").
func Disable(harnessName string) error {
	switch strings.ToLower(strings.TrimSpace(harnessName)) {
	case "antigravity":
		if err := antigravity.Disable(); err != nil {
			return err
		}
		return os.RemoveAll(filepath.Join(SkillsDir(), "project-ops"))
	case "codex":
		return os.RemoveAll(filepath.Join(SkillsDir(), "project-ops"))
	case "claude-code":
		return claudecode.Disable()
	case "all":
		if err := os.RemoveAll(filepath.Join(SkillsDir(), "project-ops")); err != nil {
			return err
		}
		if err := antigravity.Disable(); err != nil {
			return err
		}
		return claudecode.Disable()
	default:
		return fmt.Errorf("unsupported harness %q (expected antigravity, claude-code, codex, or all)", harnessName)
	}
}
