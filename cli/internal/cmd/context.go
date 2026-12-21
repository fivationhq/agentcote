package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

// ContextReport is the structured output of `cote context --json`.
type ContextReport struct {
	ProjectKey string                   `json:"project_key"`
	Workspace  string                   `json:"workspace"`
	Project    *coteclient.ProjectRecord `json:"project"`
	Events     []coteclient.EventRecord  `json:"events"`
}

// RunContext implements `cote context [--harness H] [--profile P] [--limit 5] [--json]`.
func RunContext(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("context", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	profileFlag := fs.String("profile", "", "profile name")
	limitFlag := fs.Int("limit", 5, "maximum number of recent events")
	jsonOut := fs.Bool("json", false, "output JSON")
	setUsage(fs,
		"cote context [--harness <name>] [--profile <name>] [--limit <n>] [--json]",
		"Show the current repository's AgentCote summary and recent updates for cross-machine handoff.",
		"  cote context --harness claude-code\n  cote context --harness antigravity --limit 10 --json",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "error: getwd: %v\n", err)
		return 1
	}
	key, err := projectkey.Key(cwd)
	if err != nil {
		fmt.Fprintf(stderr, "error: project key: %v\n", err)
		return 1
	}
	remote := projectkey.Remote(cwd)

	ruleList, err := rules.LoadDefault()
	if err != nil {
		fmt.Fprintf(stderr, "error: load rules: %v\n", err)
		return 1
	}
	workspace, ok := rules.Resolve(ruleList, projectkey.ResolveDir(cwd), remote)
	if !ok {
		fmt.Fprintln(stderr, "error: no workspace matched current directory")
		return 1
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}
	profile, err := cfg.Active(*profileFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	h := resolveHarness(profile, *harnessFlag, workspace)
	node, ok := profile.FindNode(h, workspace)
	if !ok {
		fmt.Fprintf(stderr, "error: not enrolled for workspace %q (harness %q)\n", workspace, h)
		return 1
	}

	pw, err := secrets.Load(h + "/" + node.NodeID)
	if err != nil {
		fmt.Fprintf(stderr, "error: load secret: %v\n", err)
		return 1
	}

	client := coteclient.New(profile.HubURL, 2*time.Second)
	tok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		fmt.Fprintf(stderr, "error: authenticate node: %v\n", err)
		return 1
	}

	proj, err := client.ProjectByKey(tok, key)
	if errors.Is(err, coteclient.ErrUnauthorized) {
		client.InvalidateToken(node.NodeID)
		tok, err = client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err == nil {
			proj, err = client.ProjectByKey(tok, key)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: fetch project: %v\n", err)
		return 1
	}
	if proj == nil {
		fmt.Fprintf(stderr, "project %q not found in workspace %s (run `cote add` to register it)\n", key, workspace)
		return 1
	}

	events, err := client.RecentEvents(tok, proj.ID, *limitFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: fetch recent events: %v\n", err)
		return 1
	}

	report := ContextReport{
		ProjectKey: key,
		Workspace:  workspace,
		Project:    proj,
		Events:     events,
	}
	if report.Events == nil {
		report.Events = []coteclient.EventRecord{}
	}

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
		return 0
	}

	fmt.Fprintf(stdout, "Project:   %s [%s]\n", proj.Title, workspace)
	fmt.Fprintf(stdout, "Key:       %s\n", proj.Key)
	if proj.Goal != "" {
		fmt.Fprintf(stdout, "Goal:      %s\n", proj.Goal)
	}
	if proj.Status != "" {
		fmt.Fprintf(stdout, "Status:    %s\n", proj.Status)
	}
	if len(events) > 0 {
		fmt.Fprintln(stdout, "Recent events:")
		for _, ev := range events {
			text, _ := ev.Payload["text"].(string)
			if text != "" {
				fmt.Fprintf(stdout, "  - [%s] %s: %s\n", ev.At, ev.Type, text)
			} else {
				fmt.Fprintf(stdout, "  - [%s] %s\n", ev.At, ev.Type)
			}
		}
	}
	if profile != nil && profile.CollabCap != "" && profile.CollabCap != config.CollabOff {
		printVerifiedMemoryHint(stdout, client, tok, key, currentSession(key, h), profile.CollabCap)
	}
	return 0
}
