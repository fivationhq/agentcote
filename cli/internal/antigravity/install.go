package antigravity

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

const hookKey = "agentcote"

// HooksPath returns $COTE_ANTIGRAVITY_HOOKS_FILE or ~/.gemini/config/hooks.json.
func HooksPath() string {
	if env := strings.TrimSpace(os.Getenv("COTE_ANTIGRAVITY_HOOKS_FILE")); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".gemini", "config", "hooks.json")
	}
	return filepath.Join(home, ".gemini", "config", "hooks.json")
}

func agentcoteHookEntry() map[string]any {
	return map[string]any{
		"enabled": true,
		"SessionStart": []map[string]any{
			{
				"type":    "command",
				"command": "cote emit --harness antigravity --from-hook SessionStart",
				"timeout": 5,
			},
		},
		"PreToolUse": []map[string]any{
			{
				"matcher": "ask_question",
				"hooks": []map[string]any{
					{
						"type":    "command",
						"command": "cote emit --harness antigravity --from-hook PreToolUse",
						"timeout": 5,
					},
				},
			},
		},
		"PreInvocation": []map[string]any{
			{
				"type":    "command",
				"command": "cote emit --harness antigravity --from-hook PreInvocation",
				"timeout": 5,
			},
		},
		"Stop": []map[string]any{
			{
				"type":    "command",
				"command": "cote emit --harness antigravity --from-hook Stop",
				"timeout": 5,
			},
			{
				"type":    "command",
				"command": "cote inbox --harness antigravity --from-stop-hook",
				"timeout": 5,
			},
		},
	}
}

func readHooksMap(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]any{}, nil
		}
		return nil, err
	}
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return map[string]any{}, nil
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	return m, nil
}

func writeHooksMap(path string, m map[string]any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	enc, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	enc = append(enc, '\n')
	return os.WriteFile(path, enc, 0644)
}

// Install merges the "agentcote" hook specification into Antigravity's hooks.json
// without clobbering any other user-configured hooks.
func Install() error {
	path := HooksPath()
	m, err := readHooksMap(path)
	if err != nil {
		return err
	}
	m[hookKey] = agentcoteHookEntry()
	return writeHooksMap(path, m)
}

// Disable marks the "agentcote" hook entry enabled=false while keeping other hooks intact.
func Disable() error {
	path := HooksPath()
	m, err := readHooksMap(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	raw, exists := m[hookKey]
	if !exists {
		return nil
	}
	if entry, ok := raw.(map[string]any); ok {
		entry["enabled"] = false
		m[hookKey] = entry
		return writeHooksMap(path, m)
	}
	delete(m, hookKey)
	return writeHooksMap(path, m)
}

// Uninstall removes the "agentcote" hook entry from hooks.json while preserving other hooks.
func Uninstall() error {
	path := HooksPath()
	m, err := readHooksMap(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if _, exists := m[hookKey]; !exists {
		return nil
	}
	delete(m, hookKey)
	return writeHooksMap(path, m)
}

// IsInstalled reports whether hooks.json contains an enabled "agentcote" hook entry.
func IsInstalled() bool {
	m, err := readHooksMap(HooksPath())
	if err != nil {
		return false
	}
	raw, exists := m[hookKey]
	if !exists {
		return false
	}
	entry, ok := raw.(map[string]any)
	if !ok {
		return false
	}
	if enabled, has := entry["enabled"].(bool); has && !enabled {
		return false
	}
	return true
}
