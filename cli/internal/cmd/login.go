package cmd

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"agent-hub/cli/internal/config"
)

// RunLogin implements `hub login --hub URL [--profile prod]`.
func RunLogin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hubURL := fs.String("hub", "", "hub base URL (e.g. https://hub.example.com)")
	profile := fs.String("profile", "prod", "profile name")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	u := strings.TrimRight(strings.TrimSpace(*hubURL), "/")
	if u == "" || (!strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://")) {
		fmt.Fprintln(stderr, "error: --hub must be an http:// or https:// URL")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}

	p := cfg.Profiles[*profile]
	p.HubURL = u
	p.ModeCap = config.ModeMonitor
	if p.Nodes == nil {
		p.Nodes = map[string]config.NodeRef{}
	}
	cfg.Profiles[*profile] = p
	cfg.Default = *profile

	if err := cfg.Save(); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "Saved hub %s (profile %q, mode %s)\n", u, *profile, p.ModeCap)
	return 0
}
