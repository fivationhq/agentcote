package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"agentcote/cli/internal/claudecode"
	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

// RunStatus implements `cote status "<text>" [--session-id S] [--harness H] [--profile P]`.
func RunStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sessionFlag := fs.String("session-id", "", "harness session id (defaults to last active session)")
	harnessFlag := fs.String("harness", "", "harness name (defaults to claude-code)")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote status [--session-id <id>] [--harness <name>] [--profile <name>] \"<summary>\"",
		"Emit a concise (<= 5 lines) status update for the current session.",
		"  cote status \"Tests passing; starting docs\"\n  cote status --harness antigravity \"Ready for review\"",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	text := strings.TrimSpace(strings.Join(fs.Args(), " "))
	if text == "" {
		fmt.Fprintln(stderr, "error: status text is required")
		return 2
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

	sessionID := strings.TrimSpace(*sessionFlag)
	if sessionID == "" {
		sessionID = ReadLastSession(key)
	}
	if sessionID == "" {
		sessionID = "manual"
	}

	ruleList, err := rules.LoadDefault()
	if err != nil {
		fmt.Fprintf(stderr, "error: load rules: %v\n", err)
		return 1
	}
	workspace, ok := rules.Resolve(ruleList, cwd, remote)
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

	h := strings.TrimSpace(*harnessFlag)
	if h == "" {
		h = defaultHarnessForWorkspace(profile, workspace)
	}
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
	token, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		fmt.Fprintf(stderr, "error: authenticate node: %v\n", err)
		return 1
	}

	ev := coteclient.Event{
		HarnessSessionID: sessionID,
		ProjectKey:       key,
		Type:             "status",
		Payload:          map[string]any{"text": text},
	}
	err = client.Event(token, ev)
	if errors.Is(err, coteclient.ErrUnauthorized) {
		client.InvalidateToken(node.NodeID)
		token, err = client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err == nil {
			err = client.Event(token, ev)
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: emit status: %v\n", err)
		return 1
	}

	if err := claudecode.TouchLastStatus(sessionID, time.Now()); err != nil {
		fmt.Fprintf(stderr, "warning: update last-status: %v\n", err)
	}
	fmt.Fprintln(stdout, "Status updated.")
	return 0
}

func defaultHarnessForWorkspace(p *config.Profile, workspace string) string {
	var found string
	for k, ref := range p.Nodes {
		if strings.EqualFold(ref.WorkspaceName, workspace) {
			if idx := strings.IndexByte(k, '/'); idx > 0 {
				h := k[:idx]
				if found == "" {
					found = h
				} else if found != h {
					return "claude-code"
				}
			}
		}
	}
	if found != "" {
		return found
	}
	return "claude-code"
}
