package cmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"agentcote/cli/internal/config"
)

// RunMode implements `cote mode [set monitor|control] [--profile P]`.
func RunMode(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote mode [set monitor|control] [--profile <name>]",
		"Inspect or change the local mode_cap for the active profile (monitor or control).",
		"  cote mode\n  cote mode set control\n  cote mode set monitor",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}

	pName := strings.TrimSpace(*profileFlag)
	if pName == "" {
		pName = cfg.Default
	}
	if pName == "" && len(cfg.Profiles) == 1 {
		for k := range cfg.Profiles {
			pName = k
		}
	}
	profile, err := cfg.Active(*profileFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	rest := fs.Args()
	if len(rest) == 0 {
		fmt.Fprintf(stdout, "mode: %s (profile %q)\n", profile.ModeCap, pName)
		if cwd, err := os.Getwd(); err == nil {
			eff, ruleMode := effectiveModeForDir(cwd, profile.ModeCap)
			if ruleMode != "" {
				fmt.Fprintf(stdout, "effective mode (current directory): %s (overridden by rules.yaml)\n", eff)
			} else {
				fmt.Fprintf(stdout, "effective mode (current directory): %s\n", eff)
			}
		}
		return 0
	}

	if rest[0] == "set" {
		if len(rest) < 2 {
			fmt.Fprintln(stderr, "error: usage: cote mode set <monitor|control>")
			return 2
		}
		target := strings.ToLower(strings.TrimSpace(rest[1]))
		if target != config.ModeMonitor && target != config.ModeControl {
			fmt.Fprintf(stderr, "error: invalid mode %q (expected monitor or control)\n", rest[1])
			return 2
		}
		profile.ModeCap = target
		cfg.Profiles[pName] = *profile
		if err := cfg.Save(); err != nil {
			fmt.Fprintf(stderr, "error: save config: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Local mode set to %q (profile %q).\n", target, pName)
		if target == config.ModeControl {
			fmt.Fprintln(stdout, "Note: remote_approval stays off — instructions and answers can only use tools already allowed locally.")
		}
		return 0
	}

	fmt.Fprintf(stderr, "error: unknown mode subcommand %q (expected: set <monitor|control>)\n", rest[0])
	return 2
}
