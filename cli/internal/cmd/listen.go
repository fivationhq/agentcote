package cmd

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

// RunListen implements `cote listen [--harness H] [--session-id S] [--rewake] [--profile P]`.
func RunListen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("listen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	sessionFlag := fs.String("session-id", "", "harness session id")
	rewakeFlag := fs.Bool("rewake", false, "print delivered message(s) and exit 2 on first delivery (Claude Code asyncRewake)")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote listen [--harness <name>] [--session-id <id>] [--rewake] [--profile <name>]",
		"Subscribe to SSE wake-up events for pending owner messages and lease/ack them (requires control mode).",
		"  cote listen\n  cote listen --harness claude-code --rewake",
	)

	if done, code := parseFlags(fs, args); done {
		return code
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
	if profile.ModeCap != config.ModeControl {
		fmt.Fprintln(stderr, `error: local mode is "monitor". Run "cote mode set control" to opt in before using cote listen.`)
		return 1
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
	sessionID := strings.TrimSpace(*sessionFlag)
	if sessionID == "" {
		sessionID = ReadLastSession(key)
	}
	if sessionID == "" {
		fmt.Fprintln(stderr, "error: no active session_id found; pass --session-id")
		return 1
	}

	remote := projectkey.Remote(cwd)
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

	// Initial lease check before opening SSE stream.
	if msgs, err := leaseAndAckInbox(client, node, pw, sessionID, key, time.Now()); err == nil && len(msgs) > 0 {
		formatted := formatLeasedMessages(msgs)
		if *rewakeFlag {
			fmt.Fprintln(stderr, formatted)
			return 2
		}
		fmt.Fprintln(stdout, formatted)
	}

	tok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		fmt.Fprintf(stderr, "error: auth node: %v\n", err)
		return 1
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	rewakeTriggered := false
	err = client.SubscribeMessages(ctx, tok, func() {
		msgs, lErr := leaseAndAckInbox(client, node, pw, sessionID, key, time.Now())
		if lErr != nil || len(msgs) == 0 {
			return
		}
		formatted := formatLeasedMessages(msgs)
		if *rewakeFlag {
			fmt.Fprintln(stderr, formatted)
			rewakeTriggered = true
			cancel()
			return
		}
		fmt.Fprintln(stdout, formatted)
	})

	if rewakeTriggered {
		return 2
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintf(stderr, "error: listen: %v\n", err)
		return 1
	}
	return 0
}
