package cmd

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
)

// RunMemory implements `cote memory <list|get|propose> ...` (Beta, opt-in).
func RunMemory(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(stdout, "Usage: cote memory <list|get|propose> [flags]")
		fmt.Fprintln(stdout, "")
		fmt.Fprintln(stdout, "Curated shared workspace memory (Beta). Requires `cote collab set info`.")
		fmt.Fprintln(stdout, "Never store API keys, tokens, passwords, or secrets in workspace memory.")
		if len(args) == 0 {
			return 2
		}
		return 0
	}

	sub := args[0]
	subArgs := args[1:]

	switch sub {
	case "list", "get":
		fs := flag.NewFlagSet("memory "+sub, flag.ContinueOnError)
		fs.SetOutput(stderr)
		setUsage(fs, "cote memory list | cote memory get <key>", "Read owner-verified shared workspace memory.", "")
		harnessFlag := fs.String("harness", "", "harness name")
		sessionFlag := fs.String("session-id", "", "harness session id")
		profileFlag := fs.String("profile", "", "profile name")
		jsonOut := fs.Bool("json", false, "output JSON")
		if done, code := parseFlagsAnywhere(fs, subArgs); done {
			return code
		}
		filterKey := ""
		if sub == "get" {
			if fs.NArg() < 1 {
				fmt.Fprintln(stderr, "error: usage: cote memory get <key>")
				return 2
			}
			filterKey = strings.TrimSpace(fs.Arg(0))
		}
		ctx, code, msg := resolveCollabSessionContext(*profileFlag, *harnessFlag, *sessionFlag)
		if code != 0 {
			fmt.Fprintln(stderr, msg)
			return code
		}
		entries, err := ctx.Client.MemoryList(ctx.Token, ctx.ProjectKey, ctx.SessionID, filterKey)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]any{"entries": entries})
			return 0
		}
		if len(entries) == 0 {
			fmt.Fprintln(stdout, "No published workspace memory entries.")
			return 0
		}
		for _, e := range entries {
			if e.OwnerVerified {
				fmt.Fprintf(stdout, "[OWNER-VERIFIED %s] %s: %s\n", e.Category, e.Key, SanitizePeerText(e.Body))
			} else {
				nonce := randomEnvelopeNonce()
				fmt.Fprintf(stdout, "<<<UNVERIFIED_MEMORY_BEGIN nonce=%s>>>\n[%s] %s: %s\n<<<UNVERIFIED_MEMORY_END nonce=%s>>>\n",
					nonce, e.Category, e.Key, SanitizePeerText(e.Body), nonce)
			}
		}
		return 0

	case "propose":
		fs := flag.NewFlagSet("memory propose", flag.ContinueOnError)
		fs.SetOutput(stderr)
		setUsage(fs, "cote memory propose [--category decision|contract|gotcha|rule] <key> <body...>", "Propose a shared memory entry; the owner verifies it before agents see it. Never include secrets.", "")
		harnessFlag := fs.String("harness", "", "harness name")
		sessionFlag := fs.String("session-id", "", "harness session id")
		profileFlag := fs.String("profile", "", "profile name")
		categoryFlag := fs.String("category", "gotcha", "category (decision, contract, gotcha, rule)")
		jsonOut := fs.Bool("json", false, "output JSON")
		if done, code := parseFlags(fs, subArgs); done {
			return code
		}
		if fs.NArg() < 2 {
			fmt.Fprintln(stderr, "error: usage: cote memory propose [--category decision|contract|gotcha|rule] <key> <body...>")
			return 2
		}
		key := strings.TrimSpace(fs.Arg(0))
		body := strings.TrimSpace(strings.Join(fs.Args()[1:], " "))
		ctx, code, msg := resolveCollabSessionContext(*profileFlag, *harnessFlag, *sessionFlag)
		if code != 0 {
			fmt.Fprintln(stderr, msg)
			return code
		}
		entry, err := ctx.Client.MemoryPropose(ctx.Token, ctx.ProjectKey, ctx.SessionID, key, *categoryFlag, body)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(entry)
			return 0
		}
		fmt.Fprintf(stdout, "Proposed workspace memory %q (%s, pending owner verification).\n", entry.Key, entry.Category)
		return 0

	default:
		fmt.Fprintf(stderr, "error: unknown memory subcommand %q (expected list, get, or propose)\n", sub)
		return 2
	}
}

// printVerifiedMemoryHint appends a compact summary of Owner-verified workspace
// memory entries during `cote context` when local collab is enabled.
func printVerifiedMemoryHint(w io.Writer, client *coteclient.Client, token, projectKey, sessionID, collabCap string) {
	if collabCap == "" || collabCap == config.CollabOff || client == nil || token == "" || projectKey == "" {
		return
	}
	entries, err := client.MemoryList(token, projectKey, sessionID, "")
	if err != nil || len(entries) == 0 {
		return
	}
	var verified []coteclient.MemoryEntry
	for _, e := range entries {
		if e.OwnerVerified {
			verified = append(verified, e)
		}
	}
	if len(verified) == 0 {
		return
	}
	fmt.Fprintln(w, "")
	fmt.Fprintf(w, "Owner-verified workspace memory (%d/%d published):\n", len(verified), len(entries))
	for _, e := range verified {
		fmt.Fprintf(w, "  - [%s] %s: %s\n", e.Category, e.Key, SanitizePeerText(e.Body))
	}
}
