package cmd

import (
	"os"
	"strings"

	"agentcote/cli/internal/config"
)

// HeadlessEnv holds zero-config cloud/headless authentication settings sourced
// strictly from environment variables (for Antigravity Remote Agents Network
// Secrets proxy mode, Claude/Codex Cloud, CI, and headless Linux/GPU servers).
type HeadlessEnv struct {
	Active    bool
	HubURL    string
	Token     string // empty in proxy mode; "cote_nt_..." in token mode
	AuthMode  string // "proxy" or "token"
	Workspace string
	ModeCap   string // "monitor" (default) or "control"
}

// ResolveHeadless checks COTE_HUB_URL + (COTE_AUTH_MODE=proxy | COTE_NODE_TOKEN).
func ResolveHeadless() HeadlessEnv {
	hubURL := strings.TrimRight(strings.TrimSpace(os.Getenv("COTE_HUB_URL")), "/")
	if hubURL == "" {
		return HeadlessEnv{}
	}
	authMode := strings.ToLower(strings.TrimSpace(os.Getenv("COTE_AUTH_MODE")))
	nodeToken := strings.TrimSpace(os.Getenv("COTE_NODE_TOKEN"))

	if authMode != "proxy" && nodeToken == "" {
		return HeadlessEnv{}
	}
	if authMode == "" {
		authMode = "token"
	}
	if authMode == "proxy" {
		nodeToken = ""
	}
	modeCap := config.ModeMonitor
	if strings.EqualFold(strings.TrimSpace(os.Getenv("COTE_MODE")), config.ModeControl) {
		modeCap = config.ModeControl
	}
	return HeadlessEnv{
		Active:    true,
		HubURL:    hubURL,
		Token:     nodeToken,
		AuthMode:  authMode,
		Workspace: strings.TrimSpace(os.Getenv("COTE_WORKSPACE")),
		ModeCap:   modeCap,
	}
}
