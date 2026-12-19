package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"agentcote/cli/internal/cmd"
)

// Version is overridden at build time via -ldflags "-X main.Version=vX.Y.Z".
var Version = "dev"

func main() {
	cmd.CLIVersion = Version
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	return runWithIO(args, os.Stdin, os.Stdout, os.Stderr)
}

func printRootHelp(w io.Writer) {
	fmt.Fprintln(w, "Usage: cote [--version] <command> [args]")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "AgentCote CLI — self-hosted, monitor-only coding-agent hub.")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Commands:")
	fmt.Fprintln(w, "  init           One-command setup: login, rules, harness skill, and enroll")
	fmt.Fprintln(w, "  login          Save AgentCote server URL for a profile")
	fmt.Fprintln(w, "  enroll         Enroll this machine and harness with AgentCote")
	fmt.Fprintln(w, "  rules          Initialize, add, or list workspace rules")
	fmt.Fprintln(w, "  setup-harness  Install monitor-only skill/plugin for a harness")
	fmt.Fprintln(w, "  doctor         Check local AgentCote readiness and node auth")
	fmt.Fprintln(w, "  add            Register the current project with AgentCote")
	fmt.Fprintln(w, "  link           Link a parent workspace folder to a nested repo (.cote.yaml)")
	fmt.Fprintln(w, "  remove         Unregister/archive the current project and silence local hooks (alias: unregister)")
	fmt.Fprintln(w, "  projects       List active projects across enrolled workspaces")
	fmt.Fprintln(w, "  context        Show current project summary and recent updates")
	fmt.Fprintln(w, "  scan           Discover local git repos and optionally register them")
	fmt.Fprintln(w, "  status         Emit a short status update for the current session")
	fmt.Fprintln(w, "  outcome        Suggest that this project is paused, dropped or done")
	fmt.Fprintln(w, "  mode           Inspect or set local mode (monitor or control)")
	fmt.Fprintln(w, "  collab         Inspect or set local opt-in collaboration level (Beta: off|info|act)")
	fmt.Fprintln(w, "  chat           Read or post in workspace collaboration chatrooms (Beta)")
	fmt.Fprintln(w, "  peers          List non-isolated peer sessions in the current workspace (Beta)")
	fmt.Fprintln(w, "  memory         List or propose curated shared workspace memory entries (Beta)")
	fmt.Fprintln(w, "  claim          Acquire, list, or release advisory TTL branch/file claims (Beta)")
	fmt.Fprintln(w, "  resources      Probe/report non-secret compute, credits, and subscription quotas (Beta)")
	fmt.Fprintln(w, "  trust          Pin owner Ed25519 control signing key and enforcement")
	fmt.Fprintln(w, "  inbox          Lease and acknowledge queued owner messages (control mode)")
	fmt.Fprintln(w, "  listen         Subscribe to SSE wake-up events for queued messages (control mode)")
	fmt.Fprintln(w, "  emit           Emit a session event (monitor-only, always exits 0)")
	fmt.Fprintln(w, "  ls             List active sessions across enrolled workspaces")
	fmt.Fprintln(w, "  watch          Continuously refresh active sessions table")
	fmt.Fprintln(w, "  console        See, answer and steer every session from one terminal")
	fmt.Fprintln(w, "  owner-login    Redeem a single-use pairing code for owner CLI access")
	fmt.Fprintln(w, "  steer          Send an owner instruction or answer to an active session")
	fmt.Fprintln(w, "  hook-test      Validate installed hooks, effective mode, and hub reachability")
	fmt.Fprintln(w, "  debug          Inspect or toggle redacted local CLI debug logging")
	fmt.Fprintln(w, "  update         Check for or install checksum-verified CLI updates")
	fmt.Fprintln(w, "  completion     Generate shell completion script (zsh, bash, fish)")
	fmt.Fprintln(w, "  reset          Remove local CLI config, credentials, state, and optional skills")
	fmt.Fprintln(w, "  help           Show help for cote or a specific subcommand")
	fmt.Fprintln(w, "  version        Print version")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "Examples:")
	fmt.Fprintln(w, "  cote init --url https://cote.example.com --harness claude-code")
	fmt.Fprintln(w, "  cote doctor --smoke --json")
	fmt.Fprintln(w, "  cote add --title \"Demo API\" --goal \"Core service\" --status \"Initial setup\"")
	fmt.Fprintln(w, "  cote mode set control")
	fmt.Fprintln(w, "  cote help init")
}

func runWithIO(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("cote", flag.ContinueOnError)
	fs.SetOutput(stderr)
	showVersion := fs.Bool("version", false, "print cote version")
	fs.Usage = func() {
		printRootHelp(stdout)
	}

	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, Version)
		return 0
	}

	rest := fs.Args()
	if len(rest) == 0 {
		printRootHelp(stderr)
		return 2
	}

	if rest[0] == "help" {
		if len(rest) == 1 {
			printRootHelp(stdout)
			return 0
		}
		return dispatch(rest[1], []string{"--help"}, stdin, stdout, stdout)
	}

	return dispatch(rest[0], rest[1:], stdin, stdout, stderr)
}

func dispatch(sub string, subArgs []string, stdin io.Reader, stdout, stderr io.Writer) int {
	switch sub {
	case "init":
		return cmd.RunInit(subArgs, stdout, stderr)
	case "login":
		return cmd.RunLogin(subArgs, stdout, stderr)
	case "enroll":
		return cmd.RunEnroll(subArgs, stdout, stderr)
	case "rules":
		return cmd.RunRules(subArgs, stdout, stderr)
	case "setup-harness":
		return cmd.RunSetupHarness(subArgs, stdout, stderr)
	case "doctor":
		return cmd.RunDoctor(subArgs, stdout, stderr)
	case "add":
		return cmd.RunAdd(subArgs, stdin, stdout, stderr)
	case "link":
		return cmd.RunLink(subArgs, stdout, stderr)
	case "remove", "unregister":
		return cmd.RunRemove(subArgs, stdout, stderr)
	case "projects":
		return cmd.RunProjects(subArgs, stdout, stderr)
	case "context":
		return cmd.RunContext(subArgs, stdout, stderr)
	case "scan":
		return cmd.RunScan(subArgs, stdout, stderr)
	case "status":
		return cmd.RunStatus(subArgs, stdout, stderr)
	case "outcome":
		return cmd.RunOutcome(subArgs, stdout, stderr)
	case "mode":
		return cmd.RunMode(subArgs, stdout, stderr)
	case "collab":
		return cmd.RunCollab(subArgs, stdin, stdout, stderr)
	case "chat":
		return cmd.RunChat(subArgs, stdout, stderr)
	case "peers":
		return cmd.RunPeers(subArgs, stdout, stderr)
	case "memory":
		return cmd.RunMemory(subArgs, stdout, stderr)
	case "claim":
		return cmd.RunClaim(subArgs, stdout, stderr)
	case "resources":
		return cmd.RunResources(subArgs, stdout, stderr)
	case "trust":
		return cmd.RunTrust(subArgs, stdin, stdout, stderr)
	case "inbox":
		return cmd.RunInbox(subArgs, stdin, stdout, stderr)
	case "update":
		return cmd.RunUpdate(subArgs, Version, stdout, stderr)
	case "listen":
		return cmd.RunListen(subArgs, stdin, stdout, stderr)
	case "emit":
		return cmd.RunEmit(subArgs, stdin, stdout)
	case "ask":
		return cmd.RunAsk(subArgs, stdin, stdout)
	case "debug":
		return cmd.RunDebug(subArgs, stdout, stderr)
	case "ls":
		return cmd.RunLs(subArgs, stdout, stderr)
	case "watch":
		return cmd.RunWatch(subArgs, stdout, stderr)
	case "console":
		return cmd.RunConsole(subArgs, stdin, stdout, stderr)
	case "owner-login":
		return cmd.RunOwnerLogin(subArgs, stdout, stderr)
	case "steer":
		return cmd.RunSteer(subArgs, stdout, stderr)
	case "hook-test":
		return cmd.RunHookTest(subArgs, stdout, stderr)
	case "completion":
		return cmd.RunCompletion(subArgs, stdout, stderr)
	case "reset":
		return cmd.RunReset(subArgs, stdin, stdout, stderr)
	case "version":
		fmt.Fprintln(stdout, Version)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command: %s\n", sub)
		printRootHelp(stderr)
		return 2
	}
}
