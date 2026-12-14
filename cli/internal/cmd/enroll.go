package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"agentcote/cli/internal/claudecode"
	"agentcote/cli/internal/config"
	"agentcote/cli/internal/harness"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/secrets"
)

// InstallClaudeCode is invoked after enrolling a claude-code harness.
var InstallClaudeCode = claudecode.Install

// InstallHarness is invoked after enrolling antigravity or codex harnesses.
var InstallHarness = harness.Install

var enrollPollInterval = 2 * time.Second

// RunEnroll implements `cote enroll --harness claude-code [--machine name] [--workspaces Personal,Acme] [--profile P]`.
func RunEnroll(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("enroll", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harness := fs.String("harness", "", "harness name (e.g. claude-code, antigravity, codex)")
	machine := fs.String("machine", "", "machine display name (defaults to hostname)")
	workspacesFlag := fs.String("workspaces", "", "comma-separated workspace names to pre-select/create on approval")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote enroll --harness <name> [--machine <name>] [--workspaces <ws1,ws2>] [--profile <name>]",
		"Enroll this machine and harness with AgentCote. Prints an approval URL and 8-character code.",
		"  cote enroll --harness claude-code\n  cote enroll --harness antigravity --workspaces Personal,Acme,Globex",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	h := strings.TrimSpace(*harness)
	if h == "" {
		fmt.Fprintln(stderr, "error: --harness is required")
		return 2
	}
	m := strings.TrimSpace(*machine)
	if m == "" {
		host, err := os.Hostname()
		if err != nil || host == "" {
			host = "demo-machine"
		}
		m = host
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}
	profileName := *profileFlag
	if profileName == "" {
		profileName = cfg.Default
	}
	if profileName == "" && len(cfg.Profiles) == 1 {
		for k := range cfg.Profiles {
			profileName = k
		}
	}
	profile, err := cfg.Active(profileName)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	client := coteclient.New(profile.HubURL, 2*time.Second)
	started, err := client.EnrollStart(m, h)
	if err != nil {
		fmt.Fprintf(stderr, "error: enroll start: %v\n", err)
		return 1
	}

	formattedCode := formatEnrollCode(started.Code)
	enrollURL := fmt.Sprintf("%s/#/enroll?code=%s", strings.TrimRight(profile.HubURL, "/"), formattedCode)
	if wsList := parseCSVWorkspaces(*workspacesFlag); len(wsList) > 0 {
		enrollURL += "&workspaces=" + url.QueryEscape(strings.Join(wsList, ","))
	}
	fmt.Fprintf(stdout, "Approve at %s  code: %s\n", enrollURL, formattedCode)

	deadline := time.Now().Add(10 * time.Minute)
	var creds []coteclient.Cred
	for {
		if time.Now().After(deadline) {
			fmt.Fprintln(stderr, "error: enrollment timed out after 10 minutes")
			return 1
		}
		time.Sleep(enrollPollInterval)
		status, c, err := client.EnrollPoll(started.EnrollID, started.PollSecret)
		if err != nil {
			if errors.Is(err, coteclient.ErrGone) {
				fmt.Fprintln(stderr, "error: enrollment expired or already collected")
				return 1
			}
			continue
		}
		if status == "approved" {
			creds = c
			break
		}
	}

	if profile.Nodes == nil {
		profile.Nodes = map[string]config.NodeRef{}
	}
	var names []string
	for _, cred := range creds {
		if err := secrets.Store(h+"/"+cred.NodeID, cred.Password); err != nil {
			fmt.Fprintf(stderr, "error: store secret for %s: %v\n", cred.WorkspaceName, err)
			return 1
		}
		profile.Nodes[h+"/"+cred.WorkspaceID] = config.NodeRef{
			NodeID:        cred.NodeID,
			Identity:      cred.Identity,
			WorkspaceID:   cred.WorkspaceID,
			WorkspaceName: cred.WorkspaceName,
		}
		names = append(names, cred.WorkspaceName)
	}

	cfg.Profiles[profileName] = *profile
	if err := cfg.Save(); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}

	if h == "claude-code" && InstallClaudeCode != nil {
		if err := InstallClaudeCode(); err != nil {
			fmt.Fprintf(stderr, "warning: claude-code plugin install: %v\n", err)
		}
	} else if (h == "antigravity" || h == "codex") && InstallHarness != nil {
		if err := InstallHarness(h); err != nil {
			fmt.Fprintf(stderr, "warning: %s skill install: %v\n", h, err)
		}
	}

	fmt.Fprintf(stdout, "Enrolled %s for workspaces: %s\n", h, strings.Join(names, ", "))
	if len(creds) > 0 {
		if tok, err := client.AuthNodeFor(creds[0].NodeID, creds[0].Identity, creds[0].Password); err == nil && tok != "" {
			tryAutoPinSigningKey(cfg, profileName, profile, client, tok, stdout)
		}
	}
	return 0
}

func formatEnrollCode(code string) string {
	clean := strings.TrimSpace(code)
	if len(clean) == 8 {
		return clean[:4] + "-" + clean[4:]
	}
	return clean
}
