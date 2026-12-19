package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

var (
	outcomeStates  = []string{"paused", "dropped", "done"}
	outcomeReasons = []string{"too_hard", "too_expensive", "waiting", "no_demand", "no_time", "replaced", "other"}
)

// RunOutcome implements `cote outcome <paused|dropped|done> [--reason R] [--note "..."]`.
// It only suggests: the owner confirms on the dashboard's Portfolio page.
func RunOutcome(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("outcome", flag.ContinueOnError)
	fs.SetOutput(stderr)
	reasonFlag := fs.String("reason", "", "why it stopped: "+strings.Join(outcomeReasons, ", "))
	noteFlag := fs.String("note", "", "short note for the owner (up to 500 characters)")
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote outcome <paused|dropped|done> [--reason <reason>] [--note \"<note>\"] [--harness <name>] [--profile <name>]",
		"Suggest to the owner that this project is paused, dropped or done. The owner confirms it on the Portfolio page.",
		"  cote outcome done --note \"Sent to the client\"\n  cote outcome dropped --reason too_hard",
	)
	if done, code := parseFlagsAnywhere(fs, args); done {
		return code
	}
	if fs.NArg() != 1 || !slices.Contains(outcomeStates, fs.Arg(0)) {
		fmt.Fprintln(stderr, "error: give one outcome: paused, dropped or done")
		return 2
	}
	state := fs.Arg(0)
	if *reasonFlag != "" && !slices.Contains(outcomeReasons, *reasonFlag) {
		fmt.Fprintf(stderr, "error: unknown reason %q: use %s\n", *reasonFlag, strings.Join(outcomeReasons, ", "))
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

	if hl := ResolveHeadless(); hl.Active {
		client := newCoteClient(hl.HubURL, 5*time.Second, hl.ModeCap)
		return reportOutcome(client.ProposeOutcome(hl.Token, key, state, *reasonFlag, *noteFlag), state, stdout, stderr)
	}

	ruleList, err := rules.LoadDefault()
	if err != nil {
		fmt.Fprintf(stderr, "error: load rules: %v\n", err)
		return 1
	}
	workspace, ruleStatus, _ := rules.ResolveMatch(ruleList, projectkey.ResolveDir(cwd), projectkey.Remote(cwd))
	if ruleStatus != rules.StatusMatched {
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
	client := newCoteClient(profile.HubURL, 5*time.Second, profile.ModeCap)
	token, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		fmt.Fprintf(stderr, "error: authenticate node: %v\n", err)
		return 1
	}
	err = client.ProposeOutcome(token, key, state, *reasonFlag, *noteFlag)
	if errors.Is(err, coteclient.ErrUnauthorized) { // the cached token expired
		client.InvalidateToken(node.NodeID)
		if token, err = client.AuthNodeFor(node.NodeID, node.Identity, pw); err == nil {
			err = client.ProposeOutcome(token, key, state, *reasonFlag, *noteFlag)
		}
	}
	return reportOutcome(err, state, stdout, stderr)
}

func reportOutcome(err error, state string, stdout, stderr io.Writer) int {
	switch {
	case err == nil:
		fmt.Fprintf(stdout, "Suggested: %s. The owner confirms it on the Portfolio page.\n", state)
		return 0
	case errors.Is(err, coteclient.ErrProjectNotOnHub):
		fmt.Fprintln(stderr, "error: this project is not on the hub yet: run `cote add` first")
	default:
		fmt.Fprintf(stderr, "error: suggest outcome: %v\n", err)
	}
	return 1
}
