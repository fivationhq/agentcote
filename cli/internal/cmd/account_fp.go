package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// canonicalHarness gives one name per harness, so aliases and case share one plan row.
func canonicalHarness(h string) string {
	h = strings.ToLower(strings.TrimSpace(h))
	if h == "claude" {
		return "claude-code"
	}
	return h
}

// accountFingerprint returns a 16-hex hash of the harness's local account identity, so the
// hub can show one row for a plan that several machines report. Only the hash leaves the
// machine. Claude Code: account plus organization. Codex: the ChatGPT account id, which is the
// workspace, so seats in one Team workspace share a row. It returns "" when no id is readable;
// the hub then keeps one row per node.
func accountFingerprint(harness string) string {
	h := canonicalHarness(harness)
	var id string
	switch h {
	case "claude-code":
		var f struct {
			OAuthAccount struct {
				AccountUUID      string `json:"accountUuid"`
				OrganizationUUID string `json:"organizationUuid"`
			} `json:"oauthAccount"`
		}
		dir := os.Getenv("CLAUDE_CONFIG_DIR")
		if dir == "" {
			dir = homeDir()
		}
		if dir != "" && readJSON(filepath.Join(dir, ".claude.json"), &f) && f.OAuthAccount.AccountUUID != "" {
			id = f.OAuthAccount.AccountUUID + "/" + f.OAuthAccount.OrganizationUUID
		}
	case "codex":
		var f struct {
			Tokens struct {
				AccountID string `json:"account_id"`
			} `json:"tokens"`
		}
		dir := os.Getenv("CODEX_HOME")
		if dir == "" && homeDir() != "" {
			dir = filepath.Join(homeDir(), ".codex")
		}
		if dir != "" && readJSON(filepath.Join(dir, "auth.json"), &f) {
			id = f.Tokens.AccountID
		}
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("agentcote-account-v1\x00" + h + "\x00" + id))
	return hex.EncodeToString(sum[:8])
}

func homeDir() string {
	d, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return d
}

// readJSON decodes a regular file of at most 32 MiB; anything else (FIFO, directory, device) is skipped.
func readJSON(path string, v any) bool {
	st, err := os.Stat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 32<<20))
	return err == nil && json.Unmarshal(b, v) == nil
}
