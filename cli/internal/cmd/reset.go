package cmd

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/harness"
	"agentcote/cli/internal/secrets"
)

// RunReset implements `cote reset [--profile P] [--keep-rules] [--skills] [--dry-run] [--yes]`.
func RunReset(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runResetWithIO(args, stdin, stdinIsTTY(), stdout, stderr)
}

func runResetWithIO(args []string, stdin io.Reader, isTTY bool, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("reset", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profileFlag := fs.String("profile", "", "reset only the named profile and its enrolled node credentials")
	keepRules := fs.Bool("keep-rules", false, "keep workspace rules.yaml during a full reset")
	skillsFlag := fs.Bool("skills", false, "also remove installed harness skills and Claude Code plugin")
	dryRun := fs.Bool("dry-run", false, "preview what would be removed without making changes")
	yesFlag := fs.Bool("yes", false, "skip confirmation prompt")
	yesShort := fs.Bool("y", false, "skip confirmation prompt (shorthand for --yes)")
	setUsage(fs,
		"cote reset [--profile <name>] [--keep-rules] [--skills] [--dry-run] [--yes]",
		"Remove local AgentCote CLI config, enrolled node credentials, state cache, and optionally harness skills.\nNever touches private-terms.txt or server data directories.",
		"  cote reset --dry-run\n  cote reset --yes\n  cote reset --keep-rules --yes\n  cote reset --profile local --yes\n  cote reset --skills --yes",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "error: unexpected argument %q (to reset one profile use --profile <name>)\n", fs.Arg(0))
		return 2
	}

	confirmed := *yesFlag || *yesShort
	targetProfile := strings.TrimSpace(*profileFlag)

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}

	cfgDir := config.ConfigDir()
	configPath := filepath.Join(cfgDir, "config.json")
	rulesPath := filepath.Join(cfgDir, "rules.yaml")
	secretsPath := filepath.Join(cfgDir, "secrets.json")
	stateDir := resetStateDirNoCreate()

	var secretKeys []string
	var fileTargets []string
	var dirTargets []string

	if targetProfile != "" {
		prof, ok := cfg.Profiles[targetProfile]
		if !ok {
			fmt.Fprintf(stderr, "error: profile %q not found in %s\n", targetProfile, configPath)
			return 1
		}
		secretKeys = collectProfileSecretKeys(prof)
	} else {
		for _, prof := range cfg.Profiles {
			secretKeys = append(secretKeys, collectProfileSecretKeys(prof)...)
		}
		sort.Strings(secretKeys)

		if fileExists(configPath) {
			fileTargets = append(fileTargets, configPath)
		}
		if fileExists(secretsPath) {
			fileTargets = append(fileTargets, secretsPath)
		}
		if !*keepRules && fileExists(rulesPath) {
			fileTargets = append(fileTargets, rulesPath)
		}
		if dirExists(stateDir) {
			dirTargets = append(dirTargets, stateDir)
		}
	}

	var skillTargets []string
	if *skillsFlag {
		skillDir := filepath.Join(harness.SkillsDir(), "project-ops")
		if dirExists(skillDir) {
			skillTargets = append(skillTargets, skillDir)
		}
		pluginDir := strings.TrimSpace(os.Getenv("COTE_CLAUDE_PLUGIN_DIR"))
		if pluginDir == "" {
			pluginDir = strings.TrimSpace(os.Getenv("HUB_CLAUDE_PLUGIN_DIR"))
		}
		if pluginDir == "" {
			pluginDir = filepath.Join(cfgDir, "claude-plugin")
		}
		if dirExists(pluginDir) {
			skillTargets = append(skillTargets, pluginDir)
		}
	}

	if targetProfile == "" && len(secretKeys) == 0 && len(fileTargets) == 0 && len(dirTargets) == 0 && !*skillsFlag {
		fmt.Fprintln(stdout, "Nothing to reset: no local AgentCote CLI config, credentials, or state found.")
		return 0
	}

	// Print planned actions.
	if *dryRun {
		fmt.Fprintln(stdout, "Dry run — would remove:")
	} else {
		fmt.Fprintln(stdout, "Planned reset:")
	}
	if targetProfile != "" {
		fmt.Fprintf(stdout, "  - profile %q from %s\n", targetProfile, configPath)
	}
	for _, k := range secretKeys {
		fmt.Fprintf(stdout, "  - credential %s\n", k)
	}
	for _, f := range fileTargets {
		fmt.Fprintf(stdout, "  - file %s\n", f)
	}
	for _, d := range dirTargets {
		fmt.Fprintf(stdout, "  - dir %s\n", d)
	}
	if *skillsFlag {
		for _, s := range skillTargets {
			fmt.Fprintf(stdout, "  - skill/plugin dir %s\n", s)
		}
		fmt.Fprintln(stdout, "  - Claude Code plugin agentcote@agentcote-local (if installed)")
	}

	if *dryRun {
		return 0
	}

	if !confirmed {
		if !isTTY {
			fmt.Fprintln(stderr, "error: refusing to reset non-interactively without --yes (or pass --dry-run to preview)")
			return 2
		}
		fmt.Fprint(stdout, "Proceed with reset? [y/N]: ")
		reader := bufio.NewReader(stdin)
		line, _ := reader.ReadString('\n')
		ans := strings.ToLower(strings.TrimSpace(line))
		if ans != "y" && ans != "yes" {
			fmt.Fprintln(stdout, "Aborted.")
			return 0
		}
	}

	// 1. Delete enrolled node credentials (ignore not-found for idempotency).
	for _, k := range secretKeys {
		if err := secrets.Delete(k); err != nil {
			low := strings.ToLower(err.Error())
			if !strings.Contains(low, "not found") && !strings.Contains(low, "could not be found") && !errors.Is(err, os.ErrNotExist) {
				fmt.Fprintf(stderr, "warning: delete credential %s: %v\n", k, err)
			}
		}
	}

	// 2. Remove profile or full CLI files.
	if targetProfile != "" {
		delete(cfg.Profiles, targetProfile)
		if len(cfg.Profiles) == 0 {
			if err := removeIfExists(configPath); err != nil {
				fmt.Fprintf(stderr, "error: remove %s: %v\n", configPath, err)
				return 1
			}
		} else {
			if cfg.Default == targetProfile {
				names := make([]string, 0, len(cfg.Profiles))
				for name := range cfg.Profiles {
					names = append(names, name)
				}
				sort.Strings(names)
				cfg.Default = names[0]
			}
			if err := cfg.Save(); err != nil {
				fmt.Fprintf(stderr, "error: save config: %v\n", err)
				return 1
			}
		}
	} else {
		for _, f := range fileTargets {
			if err := removeIfExists(f); err != nil {
				fmt.Fprintf(stderr, "error: remove %s: %v\n", f, err)
				return 1
			}
		}
		for _, d := range dirTargets {
			if err := os.RemoveAll(d); err != nil {
				fmt.Fprintf(stderr, "error: remove %s: %v\n", d, err)
				return 1
			}
		}
	}

	// 3. Optionally uninstall harness skills & Claude Code plugin.
	if *skillsFlag {
		if err := harness.UninstallAll(); err != nil {
			fmt.Fprintf(stderr, "error: uninstall skills: %v\n", err)
			return 1
		}
	}

	fmt.Fprintln(stdout, "AgentCote local CLI state reset.")
	return 0
}

func collectProfileSecretKeys(prof config.Profile) []string {
	seen := map[string]struct{}{}
	var out []string
	for k, ref := range prof.Nodes {
		if ref.NodeID == "" {
			continue
		}
		h := "claude-code"
		if idx := strings.IndexByte(k, '/'); idx > 0 {
			h = k[:idx]
		}
		sk := h + "/" + ref.NodeID
		if _, exists := seen[sk]; !exists {
			seen[sk] = struct{}{}
			out = append(out, sk)
		}
	}
	sort.Strings(out)
	return out
}

func resetStateDirNoCreate() string {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "agentcote")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".local", "state", "agentcote")
	}
	return filepath.Join(home, ".local", "state", "agentcote")
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func dirExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
