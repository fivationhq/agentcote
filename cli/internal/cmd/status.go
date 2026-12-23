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
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

// RunStatus implements `cote status "<text>" [--session-id S] [--harness H] [--profile P]`.
func RunStatus(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sessionFlag := fs.String("session-id", "", "harness session id (defaults to the session that runs the command, else the last active one)")
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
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

	sessionFor := func(harness string) string {
		if id := strings.TrimSpace(*sessionFlag); id != "" {
			return id
		}
		if id := currentSession(key, harness); id != "" {
			return id
		}
		return "manual"
	}

	if hl := ResolveHeadless(); hl.Active {
		sessionID := sessionFor(resolveHarness(nil, *harnessFlag, ""))
		client := newCoteClient(hl.HubURL, 5*time.Second, hl.ModeCap)
		ev := coteclient.Event{
			HarnessSessionID: sessionID,
			ProjectKey:       key,
			Type:             "status",
			Payload:          map[string]any{"text": text},
		}
		older := heldFiles(sessionID, heldDest(hl.HubURL, shortHash(hl.Token)))
		if err := client.Event(hl.Token, ev); err != nil {
			debuglog.Logf("status", "headless send failed: %v", err)
			fmt.Fprintf(stderr, "error: send status: %v\n", err)
			return 1
		}
		removeFiles(older)
		_ = claudecode.TouchLastStatus(sessionID, time.Now())
		debuglog.Logf("status", "headless ok project=%s", key)
		fmt.Fprintln(stdout, "✓ Status updated.")
		return 0
	}

	ruleList, err := rules.LoadDefault()
	if err != nil {
		fmt.Fprintf(stderr, "error: load rules: %v\n", err)
		return 1
	}
	workspace, ruleStatus, ruleMode := rules.ResolveMatch(ruleList, projectkey.ResolveDir(cwd), remote)
	if ruleStatus != rules.StatusMatched {
		debuglog.Logf("status", "no workspace matched cwd=%s status=%s", cwd, ruleStatus)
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

	effMode := rules.EffectiveMode(ruleMode, profile.ModeCap)
	h := resolveHarness(profile, *harnessFlag, workspace)
	sessionID := sessionFor(h)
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

	client := newCoteClient(profile.HubURL, 2*time.Second, effMode)
	token, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		debuglog.Logf("status", "auth failed node=%s err=%v", node.NodeID, err)
		fmt.Fprintf(stderr, "error: authenticate node: %v\n", err)
		return 1
	}

	ev := coteclient.Event{
		HarnessSessionID: sessionID,
		ProjectKey:       key,
		Type:             "status",
		Payload:          map[string]any{"text": text},
	}
	older := heldFiles(sessionID, heldDest(profile.HubURL, node.NodeID))
	err = client.Event(token, ev)
	if errors.Is(err, coteclient.ErrUnauthorized) {
		client.InvalidateToken(node.NodeID)
		token, err = client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err == nil {
			err = client.Event(token, ev)
		}
	}
	if err != nil {
		debuglog.Logf("status", "emit failed workspace=%s harness=%s err=%v", workspace, h, err)
		fmt.Fprintf(stderr, "error: emit status: %v\n", err)
		return 1
	}
	debuglog.Logf("status", "ok workspace=%s harness=%s mode=%s project=%s", workspace, h, effMode, key)

	removeFiles(older)
	if err := claudecode.TouchLastStatus(sessionID, time.Now()); err != nil {
		fmt.Fprintf(stderr, "warning: update last-status: %v\n", err)
	}
	fmt.Fprintln(stdout, "Status updated.")
	return 0
}
