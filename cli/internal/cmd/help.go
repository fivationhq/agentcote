package cmd

import (
	"errors"
	"flag"
	"fmt"
	"os"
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
	host := hostHarness()
	if profile == nil && host != "" {
		return host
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
		if _, ok := seen[host]; ok {
			return host
		}
		if len(seen) == 1 {
			for h := range seen {
				return h
			}
		}
	}
	return "claude-code"
}

// sessionEnv is where each harness puts its session id for the commands it runs.
var sessionEnv = map[string]string{
	"claude-code": "CLAUDE_CODE_SESSION_ID",
	"codex":       "CODEX_THREAD_ID",
}

// hostHarness returns the harness that runs this command, or "".
func hostHarness() string {
	// Codex first: when Claude Code started it, Claude Code's variable is set too.
	for _, h := range []string{"codex", "claude-code"} {
		if os.Getenv(sessionEnv[h]) != "" {
			return h
		}
	}
	return ""
}

// currentSession returns the harness session that runs this command. Without one it is
// the session that last reported from the project, or "".
func currentSession(projectKey, harness string) string {
	if env := sessionEnv[harness]; env != "" {
		if id := strings.TrimSpace(os.Getenv(env)); id != "" {
			return id
		}
	}
	return ReadLastSession(projectKey)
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
// parse errors, or (false, 0) to continue execution. Flags stop at the first
// argument, so free text after it (status summaries, chat messages) is never read as flags.
func parseFlags(fs *flag.FlagSet, args []string) (bool, int) {
	err := fs.Parse(args)
	if err == nil {
		return false, 0
	}
	if errors.Is(err, flag.ErrHelp) {
		return true, 0
	}
	return true, 2
}

// parseFlagsAnywhere is parseFlags for commands whose arguments are names, not free text
// (`cote claim file:x --ttl 5m`, `cote collab set act -y`): flags may follow arguments, and
// any other token starting with "-" is an error, so a typo never runs with defaults.
// "--" ends flags; a flag's value is taken as is, even "--".
func parseFlagsAnywhere(fs *flag.FlagSet, args []string) (bool, int) {
	var rest []string
	for i := 0; i < len(args); i++ {
		tok := args[i]
		if tok == "--" {
			rest = append(rest, args[i+1:]...)
			break
		}
		if len(tok) < 2 || tok[0] != '-' {
			rest = append(rest, tok)
			continue
		}
		name, val, hasVal := strings.Cut(strings.TrimPrefix(tok[1:], "-"), "=")
		f := fs.Lookup(name)
		if f == nil {
			if !hasVal && (name == "h" || name == "help") {
				fs.Usage()
				return true, 0
			}
			fmt.Fprintf(fs.Output(), "flag provided but not defined: %s\n", tok)
			fs.Usage()
			return true, 2
		}
		if !hasVal {
			if b, ok := f.Value.(interface{ IsBoolFlag() bool }); ok && b.IsBoolFlag() {
				val = "true"
			} else if i+1 < len(args) {
				i++
				val = args[i]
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
	_ = fs.Parse(append([]string{"--"}, rest...))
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
