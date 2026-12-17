package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// accountFingerprint returns a 16-hex hash of the harness's local account id, so the hub
// can show one row for a plan that several machines report. Only the hash leaves the
// machine. It returns "" when the harness keeps no readable account id; the hub then keeps
// one row per machine.
func accountFingerprint(harness string) string {
	var id string
	switch strings.ToLower(strings.TrimSpace(harness)) {
	case "claude-code", "claude":
		var f struct {
			OAuthAccount struct {
				AccountUUID string `json:"accountUuid"`
			} `json:"oauthAccount"`
		}
		dir := os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir, _ = os.UserHomeDir()
		}
		if readJSON(filepath.Join(dir, ".claude.json"), &f) {
			id = f.OAuthAccount.AccountUUID
		}
	case "codex":
		var f struct {
			Tokens struct {
				AccountID string `json:"account_id"`
			} `json:"tokens"`
		}
		dir := os.Getenv("CODEX_HOME")
		if dir == "" {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, ".codex")
		}
		if readJSON(filepath.Join(dir, "auth.json"), &f) {
			id = f.Tokens.AccountID
		}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("agentcote-account-v1\x00" + strings.ToLower(strings.TrimSpace(harness)) + "\x00" + id))
	return hex.EncodeToString(sum[:8])
}

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}
