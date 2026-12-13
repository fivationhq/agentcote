package rules

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"agentcote/cli/internal/config"
	"gopkg.in/yaml.v3"
)

// Rule maps a path or remote glob pattern to a workspace name (or "ask")
// and an optional per-rule mode override ("monitor" or "control").
type Rule struct {
	Match     string `yaml:"match"`
	Workspace string `yaml:"workspace"`
	Mode      string `yaml:"mode,omitempty"`
}

// Load parses a rules.yaml file. It supports either a top-level YAML sequence
// of rules or a mapping with a top-level "rules" key.
func Load(path string) ([]Rule, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return nil, nil
	}

	var list []Rule
	if err := yaml.Unmarshal(data, &list); err == nil {
		return list, nil
	}

	var wrapped struct {
		Rules []Rule `yaml:"rules"`
	}
	if err := yaml.Unmarshal(data, &wrapped); err != nil {
		return nil, err
	}
	return wrapped.Rules, nil
}

// LoadDefault loads rules from <ConfigDir>/rules.yaml.
// If the file does not exist, it returns nil, nil.
func LoadDefault() ([]Rule, error) {
	path := filepath.Join(config.ConfigDir(), "rules.yaml")
	r, err := Load(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return r, err
}

// ResolveStatus values returned by ResolveDetailed.
const (
	StatusMatched = "matched"
	StatusAsk     = "ask"
	StatusIgnore  = "ignore"
)

// ResolveMatch evaluates rules in order against both path and normalized remote,
// returning (workspace, status, modeOverride). modeOverride is "", "monitor", or "control".
func ResolveMatch(rules []Rule, path, remote string) (workspace string, status string, mode string) {
	for _, r := range rules {
		if r.Match == "" {
			continue
		}
		matched := (path != "" && globMatch(r.Match, path)) ||
			(remote != "" && globMatch(r.Match, remote))
		if !matched {
			continue
		}
		m := normalizeRuleMode(r.Mode)
		ws := strings.TrimSpace(r.Workspace)
		if strings.EqualFold(ws, "ignore") {
			return "", StatusIgnore, m
		}
		if ws == "" || strings.EqualFold(ws, "ask") {
			return "", StatusAsk, m
		}
		return ws, StatusMatched, m
	}
	return "", StatusAsk, ""
}

// EffectiveMode returns ruleMode if explicitly set to "monitor" or "control",
// otherwise falls back to profileModeCap (defaulting to "monitor").
func EffectiveMode(ruleMode, profileModeCap string) string {
	if m := normalizeRuleMode(ruleMode); m != "" {
		return m
	}
	if m := normalizeRuleMode(profileModeCap); m != "" {
		return m
	}
	return config.ModeMonitor
}

func normalizeRuleMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case config.ModeMonitor:
		return config.ModeMonitor
	case config.ModeControl:
		return config.ModeControl
	default:
		return ""
	}
}

// ResolveDetailed evaluates rules in order against both path and normalized remote.
// Globs allow '*' to match across '/'. First match wins:
//   - "ignore" (case-insensitive) returns ("", StatusIgnore)
//   - "ask" (case-insensitive), empty workspace, or no match returns ("", StatusAsk)
//   - any other workspace name returns (ws, StatusMatched)
func ResolveDetailed(rules []Rule, path, remote string) (workspace string, status string) {
	ws, st, _ := ResolveMatch(rules, path, remote)
	return ws, st
}

// Resolve evaluates rules in order against both path and normalized remote.
// Globs allow '*' to match across '/'. First match wins; workspace "ask",
// "ignore" (case-insensitive), or no match returns ("", false).
func Resolve(rules []Rule, path, remote string) (workspace string, ok bool) {
	ws, status := ResolveDetailed(rules, path, remote)
	return ws, status == StatusMatched
}

// globMatch matches text against pattern where '*' matches any sequence of
// runes (including '/') and '?' matches any single rune.
func globMatch(pattern, text string) bool {
	p := []rune(pattern)
	t := []rune(text)
	pi, ti := 0, 0
	starIdx, matchIdx := -1, 0

	for ti < len(t) {
		if pi < len(p) && (p[pi] == '?' || p[pi] == t[ti]) {
			pi++
			ti++
		} else if pi < len(p) && p[pi] == '*' {
			starIdx = pi
			matchIdx = ti
			pi++
		} else if starIdx != -1 {
			pi = starIdx + 1
			matchIdx++
			ti = matchIdx
		} else {
			return false
		}
	}
	for pi < len(p) && p[pi] == '*' {
		pi++
	}
	return pi == len(p)
}
