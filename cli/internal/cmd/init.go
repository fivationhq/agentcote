package cmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/harness"
)

// RunInit implements `cote init --url <url> [--harness antigravity|claude-code|codex] [--workspace ask|Personal] [--workspaces Personal,Acme] [--machine name] [--profile P] [--skip-enroll]`.
// Also accepts `--hub` as an alias for `--url`.
func RunInit(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(stderr)
	urlFlag := fs.String("url", "", "AgentCote server URL (e.g. https://cote.example.com)")
	hubAlias := fs.String("hub", "", "alias for --url")
	harnessFlag := fs.String("harness", "claude-code", "harness name (antigravity, claude-code, codex)")
	workspace := fs.String("workspace", "ask", "default workspace for initial rules.yaml if absent")
	workspacesFlag := fs.String("workspaces", "", "comma-separated workspaces to enroll/create during approval")
	machine := fs.String("machine", "", "machine display name (defaults to hostname)")
	profileFlag := fs.String("profile", "prod", "profile name")
	skipEnroll := fs.Bool("skip-enroll", false, "skip node enrollment step")
	setUsage(fs,
		"cote init --url <url> [--harness <name>] [--workspace <default>] [--workspaces <ws1,ws2>] [--machine <name>] [--profile <name>] [--skip-enroll]",
		"One-command setup: saves server URL, initializes rules.yaml if absent, installs harness skill, enrolls this machine, and runs doctor.",
		"  cote init --url https://cote.example.com --harness claude-code\n  cote init --url https://cote.example.com --harness antigravity",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	u := strings.TrimSpace(*urlFlag)
	if u == "" {
		u = strings.TrimSpace(*hubAlias)
	}
	if u == "" {
		fmt.Fprintln(stderr, "error: --url is required")
		return 2
	}
	h := strings.TrimSpace(*harnessFlag)
	if h == "" {
		h = "claude-code"
	}
	pName := strings.TrimSpace(*profileFlag)
	if pName == "" {
		pName = "prod"
	}

	// 1. Save AgentCote URL (monitor-only).
	if code := RunLogin([]string{"--url", u, "--profile", pName}, stdout, stderr); code != 0 {
		return code
	}

	// 2. Initialize rules.yaml only if it does not already exist.
	rulesPath := filepath.Join(config.ConfigDir(), "rules.yaml")
	createdDefaultRules := false
	if _, err := os.Stat(rulesPath); os.IsNotExist(err) {
		ws := strings.TrimSpace(*workspace)
		if ws == "" {
			ws = "ask"
			createdDefaultRules = true
		}
		if code := RunRules([]string{"init", "--workspace", ws}, stdout, stderr); code != 0 {
			return code
		}
	} else {
		fmt.Fprintf(stdout, "Keeping existing rules at %s\n", rulesPath)
	}

	// 3. Install monitor-only harness skill/plugin.
	if err := harness.Install(h); err != nil {
		fmt.Fprintf(stderr, "warning: setup-harness %s: %v\n", h, err)
	} else {
		fmt.Fprintf(stdout, "Configured harness %q.\n", h)
		if strings.EqualFold(h, "claude-code") || strings.EqualFold(h, "all") {
			fmt.Fprintln(stdout, "Tip: in any already-open Claude Code session, run /reload-plugins (or restart Claude Code) to activate the new hooks.")
		}
	}

	// 4. Enroll if not skipped and no node exists yet for this harness.
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}
	profile, err := cfg.Active(pName)
	if err != nil {
		fmt.Fprintf(stderr, "error: active profile: %v\n", err)
		return 1
	}

	requestedWS := parseCSVWorkspaces(*workspacesFlag)
	needEnroll := false
	if len(requestedWS) > 0 {
		for _, ws := range requestedWS {
			if _, ok := profile.FindNode(h, ws); !ok {
				needEnroll = true
				break
			}
		}
	} else {
		prefix := h + "/"
		alreadyEnrolled := false
		for k := range profile.Nodes {
			if strings.HasPrefix(k, prefix) {
				alreadyEnrolled = true
				break
			}
		}
		needEnroll = !alreadyEnrolled
	}

	if !*skipEnroll && needEnroll {
		client := coteclient.New(profile.HubURL, 2*time.Second)
		if err := client.Health(); err != nil {
			fmt.Fprintf(stderr, "error: AgentCote unreachable at %s: %v\n", profile.HubURL, err)
			return 1
		}
		enrollArgs := []string{"--harness", h, "--profile", pName}
		if m := strings.TrimSpace(*machine); m != "" {
			enrollArgs = append(enrollArgs, "--machine", m)
		}
		if len(requestedWS) > 0 {
			enrollArgs = append(enrollArgs, "--workspaces", strings.Join(requestedWS, ","))
		}
		if code := RunEnroll(enrollArgs, stdout, stderr); code != 0 {
			return code
		}
	} else if !needEnroll {
		fmt.Fprintf(stdout, "Harness %q is already enrolled; skipping enrollment.\n", h)
	}

	// 4b. If rules.yaml was just created with default "* -> ask" and the user
	// enrolled exactly one workspace, set that workspace as the catch-all so
	// sessions work immediately out of the box.
	if createdDefaultRules {
		if cfg2, err := config.Load(); err == nil {
			if p2, err := cfg2.Active(pName); err == nil {
				wsList := enrolledWorkspaces(p2, h)
				if len(wsList) == 1 {
					if code := RunRules([]string{"init", "--workspace", wsList[0], "--force"}, io.Discard, stderr); code == 0 {
						fmt.Fprintf(stdout, "✓ Default workspace rule set to \"*\" → %s (single enrolled workspace).\n", wsList[0])
					}
				} else if len(wsList) > 1 {
					fmt.Fprintln(stdout, "Tip: multiple workspaces enrolled (default \"* -> ask\"). Running `cote add` in a repo auto-saves its workspace rule.")
				}
			}
		}
	}

	// 5. Print doctor summary.
	fmt.Fprintln(stdout)
	docCode := RunDoctor([]string{"--harness", h, "--profile", pName}, stdout, stderr)
	if *skipEnroll {
		return 0
	}
	return docCode
}
