package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/rules"
	"gopkg.in/yaml.v3"
)

// RunRules implements `cote rules <init|add|list> ...`.
func RunRules(args []string, stdout, stderr io.Writer) int {
	printHelp := func(w io.Writer) {
		fmt.Fprintln(w, "Usage: cote rules <init|add|list> [flags]")
		fmt.Fprintln(w, "\nManage local workspace matching rules in rules.yaml.")
		fmt.Fprintln(w, "\nExamples:")
		fmt.Fprintln(w, "  cote rules init --workspace ask")
		fmt.Fprintln(w, "  cote rules add --match \"github.com/acme/*\" --workspace Acme")
		fmt.Fprintln(w, "  cote rules list")
	}
	if len(args) == 0 {
		printHelp(stderr)
		return 2
	}
	if args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		printHelp(stdout)
		return 0
	}

	switch args[0] {
	case "init":
		return runRulesInit(args[1:], stdout, stderr)
	case "add":
		return runRulesAdd(args[1:], stdout, stderr)
	case "list":
		return runRulesList(args[1:], stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown rules subcommand: %s\n", args[0])
		fmt.Fprintln(stderr, "Usage: cote rules <init|add|list> [flags]")
		return 2
	}
}

func runRulesInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rules init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	ws := fs.String("workspace", "ask", "default catch-all workspace (e.g. ask or Personal)")
	force := fs.Bool("force", false, "overwrite existing rules.yaml")
	setUsage(fs,
		"cote rules init [--workspace <name>] [--force]",
		"Create an initial rules.yaml with a default catch-all rule.",
		"  cote rules init --workspace ask\n  cote rules init --workspace Personal --force",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	w := strings.TrimSpace(*ws)
	if w == "" {
		w = "ask"
	}

	path := filepath.Join(config.ConfigDir(), "rules.yaml")
	if !*force {
		if _, err := os.Stat(path); err == nil {
			fmt.Fprintf(stderr, "error: %s already exists (pass --force to overwrite)\n", path)
			return 1
		}
	}

	initial := []rules.Rule{{Match: "*", Workspace: w}}
	if err := saveRulesFile(path, initial); err != nil {
		fmt.Fprintf(stderr, "error: write %s: %v\n", path, err)
		return 1
	}
	fmt.Fprintf(stdout, "Initialized %s (default: * -> %s)\n", path, w)
	return 0
}

func runRulesAdd(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rules add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	match := fs.String("match", "", "glob pattern for path or git remote")
	ws := fs.String("workspace", "", "workspace name (or ask, ignore)")
	modeFlag := fs.String("mode", "", "optional per-rule mode override (monitor or control)")
	setUsage(fs,
		"cote rules add --match <glob> --workspace <name> [--mode <monitor|control>]",
		"Add a workspace matching rule before any catch-all '*' rule (use --workspace ignore to silence a repo, or --mode to override local mode).",
		"  cote rules add --match \"github.com/acme/*\" --workspace Acme\n  cote rules add --match \"github.com/acme/sandbox\" --workspace Acme --mode control\n  cote rules add --match \"github.com/acme/demo-old\" --workspace ignore",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	m := strings.TrimSpace(*match)
	w := strings.TrimSpace(*ws)
	if m == "" || w == "" {
		fmt.Fprintln(stderr, "error: --match and --workspace are required")
		return 2
	}
	mode := strings.ToLower(strings.TrimSpace(*modeFlag))
	if mode != "" && mode != config.ModeMonitor && mode != config.ModeControl {
		fmt.Fprintf(stderr, "error: invalid --mode %q (expected monitor or control)\n", *modeFlag)
		return 2
	}

	path := filepath.Join(config.ConfigDir(), "rules.yaml")
	existing, err := rules.Load(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(stderr, "error: load %s: %v\n", path, err)
		return 1
	}

	newRule := rules.Rule{Match: m, Workspace: w, Mode: mode}
	if strings.EqualFold(w, "ignore") {
		newRule.Workspace = "ignore"
		filtered := make([]rules.Rule, 0, len(existing)+1)
		filtered = append(filtered, newRule)
		for _, r := range existing {
			if r.Match == m && strings.EqualFold(r.Workspace, "ignore") {
				continue
			}
			filtered = append(filtered, r)
		}
		existing = filtered
	} else {
		inserted := false
		if m != "*" {
			for i, r := range existing {
				if r.Match == "*" {
					updated := make([]rules.Rule, 0, len(existing)+1)
					updated = append(updated, existing[:i]...)
					updated = append(updated, newRule)
					updated = append(updated, existing[i:]...)
					existing = updated
					inserted = true
					break
				}
			}
		}
		if !inserted {
			existing = append(existing, newRule)
		}
	}

	if err := saveRulesFile(path, existing); err != nil {
		fmt.Fprintf(stderr, "error: write %s: %v\n", path, err)
		return 1
	}
	if newRule.Mode != "" {
		fmt.Fprintf(stdout, "Added rule: %q -> %s (mode: %s)\n", m, newRule.Workspace, newRule.Mode)
	} else {
		fmt.Fprintf(stdout, "Added rule: %q -> %s\n", m, newRule.Workspace)
	}
	return 0
}

func prependIgnoreRule(match string) (string, error) {
	path := filepath.Join(config.ConfigDir(), "rules.yaml")
	existing, err := rules.Load(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return path, err
	}
	filtered := make([]rules.Rule, 0, len(existing)+1)
	filtered = append(filtered, rules.Rule{Match: match, Workspace: "ignore"})
	for _, r := range existing {
		if r.Match == match && strings.EqualFold(r.Workspace, "ignore") {
			continue
		}
		filtered = append(filtered, r)
	}
	if err := saveRulesFile(path, filtered); err != nil {
		return path, err
	}
	return path, nil
}

func runRulesList(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("rules list", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setUsage(fs,
		"cote rules list",
		"Print all rules in rules.yaml in evaluation order.",
		"  cote rules list",
	)
	if done, code := parseFlags(fs, args); done {
		return code
	}

	path := filepath.Join(config.ConfigDir(), "rules.yaml")
	list, err := rules.Load(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fmt.Fprintf(stdout, "No rules file at %s (run `cote rules init`).\n", path)
			return 0
		}
		fmt.Fprintf(stderr, "error: load %s: %v\n", path, err)
		return 1
	}
	if len(list) == 0 {
		fmt.Fprintf(stdout, "No rules defined in %s.\n", path)
		return 0
	}
	for i, r := range list {
		if r.Mode != "" {
			fmt.Fprintf(stdout, "%d. %s -> %s [mode: %s]\n", i+1, r.Match, r.Workspace, r.Mode)
		} else {
			fmt.Fprintf(stdout, "%d. %s -> %s\n", i+1, r.Match, r.Workspace)
		}
	}
	return 0
}

func saveRulesFile(path string, list []rules.Rule) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := yaml.Marshal(list)
	if err != nil {
		return err
	}

	tmp, err := os.CreateTemp(dir, "rules-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
