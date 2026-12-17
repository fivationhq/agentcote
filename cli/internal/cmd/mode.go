package cmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/signing"
)

// RunMode implements `cote mode [set monitor|control] [--require-signed|--allow-unsigned] [--profile P]`.
func RunMode(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("mode", flag.ContinueOnError)
	fs.SetOutput(stderr)
	profileFlag := fs.String("profile", "", "profile name")
	requireSigned := fs.Bool("require-signed", false, "require valid Ed25519 signatures on all control messages")
	allowUnsigned := fs.Bool("allow-unsigned", false, "allow unsigned control messages")
	setUsage(fs,
		"cote mode [set monitor|control] [--require-signed | --allow-unsigned] [--profile <name>]",
		"Inspect or change the local mode_cap and control-signing enforcement for the active profile.",
		"  cote mode\n  cote mode set control\n  cote mode set control --require-signed\n  cote mode set monitor",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	if *requireSigned && *allowUnsigned {
		fmt.Fprintln(stderr, "error: cannot combine --require-signed and --allow-unsigned")
		return 2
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
	// Also allow flags placed after `set control` (e.g. `cote mode set control --require-signed`).
	for len(rest) > 2 {
		switch rest[2] {
		case "--require-signed":
			*requireSigned = true
			rest = append(rest[:2], rest[3:]...)
		case "--allow-unsigned":
			*allowUnsigned = true
			rest = append(rest[:2], rest[3:]...)
		default:
			goto doneTrailingFlags
		}
	}
doneTrailingFlags:

	if len(rest) == 0 && !*requireSigned && !*allowUnsigned {
		fmt.Fprintf(stdout, "mode: %s (profile %q)\n", profile.ModeCap, pName)
		if cwd, err := os.Getwd(); err == nil {
			eff, ruleMode := effectiveModeForDir(cwd, profile.ModeCap)
			if ruleMode != "" {
				fmt.Fprintf(stdout, "effective mode (current directory): %s (overridden by rules.yaml)\n", eff)
			} else {
				fmt.Fprintf(stdout, "effective mode (current directory): %s\n", eff)
			}
		}
		switch profile.SigningPolicy() {
		case "required":
			fmt.Fprintf(stdout, "control signing: required (pinned %s)\n", signing.FormatKeyID(profile.OwnerKeyID))
		case "pinned":
			fmt.Fprintf(stdout, "control signing: optional (pinned %s)\n", signing.FormatKeyID(profile.OwnerKeyID))
		default:
			fmt.Fprintln(stdout, "control signing: off (unsigned allowed; run `cote trust` to pin owner key)")
		}
		return 0
	}

	if len(rest) > 0 && rest[0] == "set" {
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
	} else if len(rest) > 0 {
		fmt.Fprintf(stderr, "error: unknown mode subcommand %q (expected: set <monitor|control>)\n", rest[0])
		return 2
	}

	if *requireSigned {
		if strings.TrimSpace(profile.OwnerPubKey) == "" {
			fmt.Fprintln(stderr, "error: no owner signing key is pinned yet; run `cote trust --require-signed` first")
			return 1
		}
		profile.RequireSignedControl = true
	} else if *allowUnsigned {
		profile.RequireSignedControl = false
	}

	cfg.Profiles[pName] = *profile
	if err := cfg.Save(); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}
	syncProfileTelemetry(profile)
	pushMachinePolicy(pName, stderr)
	fmt.Fprintf(stdout, "Local mode set to %q (profile %q).\n", profile.ModeCap, pName)
	if profile.ModeCap == config.ModeControl {
		fmt.Fprintln(stdout, "Note: remote_approval stays off — instructions and answers can only use tools already allowed locally.")
	}
	if profile.RequireSignedControl {
		fmt.Fprintf(stdout, "Control signing: REQUIRED (pinned %s).\n", signing.FormatKeyID(profile.OwnerKeyID))
	} else if *allowUnsigned {
		fmt.Fprintln(stdout, "Control signing: optional (unsigned messages allowed).")
	}
	return 0
}
