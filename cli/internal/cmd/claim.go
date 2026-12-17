package cmd

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"
)

// RunClaim implements `cote claim <list | release <resource> | <resource> [--ttl 30m] [--note "..."]>`.
func RunClaim(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, "Usage: cote claim <list | release <resource> | <resource> [--ttl 30m] [--note \"...\"]>")
		fmt.Fprintln(stdout, "")
		fmt.Fprintln(stdout, "Advisory TTL claims on repo branches/files to avoid multi-agent conflicts (Beta).")
		if len(args) == 0 {
			return 2
		}
		return 0
	}

	sub := args[0]
	switch sub {
	case "list":
		fs := flag.NewFlagSet("claim list", flag.ContinueOnError)
		fs.SetOutput(stderr)
		setUsage(fs, "cote claim list [--json]", "List active advisory claims in this workspace.", "")
		harnessFlag := fs.String("harness", "", "harness name")
		sessionFlag := fs.String("session-id", "", "harness session id")
		profileFlag := fs.String("profile", "", "profile name")
		jsonOut := fs.Bool("json", false, "output JSON")
		if done, code := parseFlagsAnywhere(fs, args[1:]); done {
			return code
		}
		ctx, code, msg := resolveCollabSessionContext(*profileFlag, *harnessFlag, *sessionFlag)
		if code != 0 {
			fmt.Fprintln(stderr, msg)
			return code
		}
		claims, err := ctx.Client.ClaimsList(ctx.Token, ctx.ProjectKey, ctx.SessionID)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"claims": claims})
			return 0
		}
		if len(claims) == 0 {
			fmt.Fprintln(stdout, "No active claims in this workspace.")
			return 0
		}
		for _, c := range claims {
			mine := ""
			if c.IsMine {
				mine = " (mine)"
			}
			fmt.Fprintf(stdout, "%s · %s — %s%s (expires %s)\n", c.ProjectTitle, c.Resource, c.HolderLabel, mine, c.ExpiresAt)
		}
		return 0

	case "release":
		fs := flag.NewFlagSet("claim release", flag.ContinueOnError)
		fs.SetOutput(stderr)
		setUsage(fs, "cote claim release <resource>", "Release this session's claim on a resource.", "")
		harnessFlag := fs.String("harness", "", "harness name")
		sessionFlag := fs.String("session-id", "", "harness session id")
		profileFlag := fs.String("profile", "", "profile name")
		if done, code := parseFlagsAnywhere(fs, args[1:]); done {
			return code
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(stderr, "error: usage: cote claim release <resource>")
			return 2
		}
		resName := strings.TrimSpace(fs.Arg(0))
		ctx, code, msg := resolveCollabSessionContext(*profileFlag, *harnessFlag, *sessionFlag)
		if code != 0 {
			fmt.Fprintln(stderr, msg)
			return code
		}
		n, err := ctx.Client.ClaimRelease(ctx.Token, ctx.ProjectKey, ctx.SessionID, resName)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "Released %d claim(s) on %q.\n", n, resName)
		return 0

	default:
		fs := flag.NewFlagSet("claim", flag.ContinueOnError)
		fs.SetOutput(stderr)
		setUsage(fs, "cote claim <resource> [--ttl 30m] [--note \"...\"]", "Claim a branch or file for a while so other agents in this repo avoid it (advisory).", "")
		harnessFlag := fs.String("harness", "", "harness name")
		sessionFlag := fs.String("session-id", "", "harness session id")
		profileFlag := fs.String("profile", "", "profile name")
		ttlFlag := fs.String("ttl", "30m", "claim duration (e.g. 30m, 2h; max 4h)")
		noteFlag := fs.String("note", "", "short note describing active work")
		jsonOut := fs.Bool("json", false, "output JSON")
		if done, code := parseFlagsAnywhere(fs, args); done {
			return code
		}
		if fs.NArg() < 1 {
			fmt.Fprintln(stderr, "error: usage: cote claim <resource> [--ttl 30m] [--note \"...\"]")
			return 2
		}
		resName := strings.TrimSpace(fs.Arg(0))
		ttlMin := 30
		if d, err := time.ParseDuration(strings.TrimSpace(*ttlFlag)); err == nil && d > 0 {
			ttlMin = int(d.Minutes())
			if ttlMin < 1 {
				ttlMin = 1
			}
			if ttlMin > 240 {
				ttlMin = 240
			}
		}
		ctx, code, msg := resolveCollabSessionContext(*profileFlag, *harnessFlag, *sessionFlag)
		if code != 0 {
			fmt.Fprintln(stderr, msg)
			return code
		}
		c, err := ctx.Client.ClaimAcquire(ctx.Token, ctx.ProjectKey, ctx.SessionID, resName, strings.TrimSpace(*noteFlag), ttlMin)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(c)
			return 0
		}
		fmt.Fprintf(stdout, "Claimed %q until %s.\n", c.Resource, c.ExpiresAt)
		return 0
	}
}
