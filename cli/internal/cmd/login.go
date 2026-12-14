package cmd

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"agentcote/cli/internal/config"
)

// RunLogin implements `cote login --url URL [--profile prod]` (also accepts `--hub` alias).
func RunLogin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	urlFlag := fs.String("url", "", "AgentCote server URL (e.g. https://cote.example.com)")
	hubAlias := fs.String("hub", "", "alias for --url")
	profile := fs.String("profile", "prod", "profile name")
	setUsage(fs,
		"cote login --url <url> [--profile <name>]",
		"Save the AgentCote server URL for a profile (monitor-only).",
		"  cote login --url https://cote.example.com\n  cote login --url http://127.0.0.1:8090 --profile local",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	rawURL := strings.TrimSpace(*urlFlag)
	if rawURL == "" {
		rawURL = strings.TrimSpace(*hubAlias)
	}
	u := strings.TrimRight(rawURL, "/")
	if u == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
		fmt.Fprintln(stderr, "error: --url must be an http:// or https:// URL")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}

	p := cfg.Profiles[*profile]
	p.HubURL = u
	if p.ModeCap == "" {
		p.ModeCap = config.ModeMonitor
	}
	if p.Nodes == nil {
		p.Nodes = map[string]config.NodeRef{}
	}
	cfg.Profiles[*profile] = p
	cfg.Default = *profile

	if err := cfg.Save(); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Saved AgentCote %s (profile %q, mode %s)\n", u, *profile, p.ModeCap)
	return 0
}
