package cmd

import (
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
)

func newCoteClient(baseURL string, timeout time.Duration, mode string) *coteclient.Client {
	c := coteclient.New(baseURL, timeout).WithTelemetry(mode, CLIVersion)
	if cfg, err := config.Load(); err == nil {
		if id, changed := cfg.EnsureInstallationID(); id != "" {
			// The hub pins the first id it sees, so a new id is sent only once it is saved.
			// A failed save never fails a command; the id is simply left out this time.
			if !changed || cfg.Save() == nil {
				c.WithInstallation(id)
			}
		}
		if p, err := cfg.Active(""); err == nil && p != nil {
			c.WithSigningPolicy(p.SigningPolicy())
		}
	}
	return c
}

func effectiveModeForDir(cwd, profileModeCap string) (effective, ruleMode string) {
	if cwd != "" {
		if ruleList, err := rules.LoadDefault(); err == nil && len(ruleList) > 0 {
			remote := projectkey.Remote(cwd)
			_, _, ruleMode = rules.ResolveMatch(ruleList, projectkey.ResolveDir(cwd), remote)
		}
	}
	return rules.EffectiveMode(ruleMode, profileModeCap), ruleMode
}

func resolveProfileName(cfg *config.Config, profileFlag string) string {
	name := strings.TrimSpace(profileFlag)
	if name != "" {
		return name
	}
	if cfg == nil {
		return "default"
	}
	if cfg.Default != "" {
		return cfg.Default
	}
	if len(cfg.Profiles) == 1 {
		for k := range cfg.Profiles {
			return k
		}
	}
	return "default"
}

// resolveHarness returns flagVal if non-empty. Otherwise it inspects
// profile.Nodes (filtered by workspace when non-empty, else across all nodes):
// if exactly one harness is enrolled, that harness is returned; otherwise it
// falls back to "claude-code".
func resolveHarness(profile *config.Profile, flagVal, workspace string) string {
	if h := strings.TrimSpace(flagVal); h != "" {
		return h
	}
	if profile != nil && len(profile.Nodes) > 0 {
		seen := map[string]struct{}{}
		for k, ref := range profile.Nodes {
			if workspace != "" && !strings.EqualFold(ref.WorkspaceName, workspace) {
				continue
			}
			parts := strings.SplitN(k, "/", 2)
			if len(parts) > 0 && parts[0] != "" {
				seen[parts[0]] = struct{}{}
			}
		}
		if len(seen) == 1 {
			for h := range seen {
				return h
			}
		}
	}
	return "claude-code"
}

// setUsage configures a consistent self-documenting Usage + Flags + Examples
// help block for a subcommand.
func setUsage(fs *flag.FlagSet, usage, desc, examples string) {
	fs.Usage = func() {
		w := fs.Output()
		fmt.Fprintf(w, "Usage: %s\n", usage)
		if desc != "" {
			fmt.Fprintf(w, "\n%s\n", desc)
		}
		fmt.Fprintln(w, "\nFlags:")
		fs.PrintDefaults()
		if examples != "" {
			fmt.Fprintf(w, "\nExamples:\n%s\n", strings.TrimRight(examples, "\n"))
		}
	}
}

// parseFlags parses flags and returns (true, 0) on --help/-h, (true, 2) on
// parse errors, or (false, 0) to continue execution.
func parseFlags(fs *flag.FlagSet, args []string) (bool, int) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return true, 0
		}
		return true, 2
	}
	// Flags may also follow arguments (`cote claim file:x --ttl 5m`). Only a token naming a
	// defined flag is taken as one, so free text like "- done" stays an argument; an explicit
	// "--" ends flag parsing as usual.
	if n := len(args) - fs.NArg(); n > 0 && args[n-1] == "--" {
		return false, 0
	}
	var rest []string
	moved := false
	for tail := fs.Args(); len(tail) > 0; tail = tail[1:] {
		tok := tail[0]
		if tok == "--" {
			rest, moved = append(rest, tail[1:]...), true
			break
		}
		var f *flag.Flag
		name, val, hasVal := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(tok, "-"), "-"), "=")
		if strings.HasPrefix(tok, "-") && name != "" {
			f = fs.Lookup(name)
			if f == nil && !hasVal && (name == "h" || name == "help") {
				fs.Usage()
				return true, 0
			}
		}
		if f == nil {
			rest = append(rest, tok)
			continue
		}
		moved = true
		if !hasVal {
			if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
				val = "true"
			} else if len(tail) > 1 {
				val, tail = tail[1], tail[1:]
			} else {
				fmt.Fprintf(fs.Output(), "flag needs an argument: %s\n", tok)
				return true, 2
			}
		}
		if err := fs.Set(name, val); err != nil {
			fmt.Fprintf(fs.Output(), "invalid value %q for flag %s: %v\n", val, tok, err)
			return true, 2
		}
	}
	if moved {
		_ = fs.Parse(append([]string{"--"}, rest...))
	}
	return false, 0
}

// parseCSVWorkspaces splits a comma-separated workspace list, trims items,
// deduplicates case-insensitively, and returns the cleaned slice.
func parseCSVWorkspaces(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, name)
	}
	return out
}
