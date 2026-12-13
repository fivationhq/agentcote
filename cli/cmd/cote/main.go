package main

import (
	"flag"
	"fmt"
	"os"

	"agentcote/cli/internal/cmd"
)

// Version is overridden at build time via -ldflags "-X main.Version=vX.Y.Z".
var Version = "dev"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	fs := flag.NewFlagSet("cote", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	showVersion := fs.Bool("version", false, "print cote version")
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: cote [--version] <command> [args]")
		fmt.Fprintln(os.Stderr, "Commands:")
		fmt.Fprintln(os.Stderr, "  init           One-command setup: login, rules, harness skill, and enroll")
		fmt.Fprintln(os.Stderr, "  login          Save AgentCote server URL for a profile")
		fmt.Fprintln(os.Stderr, "  enroll         Enroll this machine and harness with AgentCote")
		fmt.Fprintln(os.Stderr, "  rules          Initialize, add, or list workspace rules")
		fmt.Fprintln(os.Stderr, "  setup-harness  Install monitor-only skill/plugin for a harness")
		fmt.Fprintln(os.Stderr, "  doctor         Check local AgentCote readiness and node auth")
		fmt.Fprintln(os.Stderr, "  add            Register the current project with AgentCote")
		fmt.Fprintln(os.Stderr, "  projects       List active projects across enrolled workspaces")
		fmt.Fprintln(os.Stderr, "  context        Show current project summary and recent updates")
		fmt.Fprintln(os.Stderr, "  scan           Discover local git repos and optionally register them")
		fmt.Fprintln(os.Stderr, "  status         Emit a short status update for the current session")
		fmt.Fprintln(os.Stderr, "  emit           Emit a session event (monitor-only, always exits 0)")
		fmt.Fprintln(os.Stderr, "  version        Print version")
	}

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *showVersion {
		fmt.Println(Version)
		return 0
	}

	rest := fs.Args()
	if len(rest) == 0 {
		fs.Usage()
		return 2
	}

	switch rest[0] {
	case "init":
		return cmd.RunInit(rest[1:], os.Stdout, os.Stderr)
	case "login":
		return cmd.RunLogin(rest[1:], os.Stdout, os.Stderr)
	case "enroll":
		return cmd.RunEnroll(rest[1:], os.Stdout, os.Stderr)
	case "rules":
		return cmd.RunRules(rest[1:], os.Stdout, os.Stderr)
	case "setup-harness":
		return cmd.RunSetupHarness(rest[1:], os.Stdout, os.Stderr)
	case "doctor":
		return cmd.RunDoctor(rest[1:], os.Stdout, os.Stderr)
	case "add":
		return cmd.RunAdd(rest[1:], os.Stdin, os.Stdout, os.Stderr)
	case "projects":
		return cmd.RunProjects(rest[1:], os.Stdout, os.Stderr)
	case "context":
		return cmd.RunContext(rest[1:], os.Stdout, os.Stderr)
	case "scan":
		return cmd.RunScan(rest[1:], os.Stdout, os.Stderr)
	case "status":
		return cmd.RunStatus(rest[1:], os.Stdout, os.Stderr)
	case "emit":
		return cmd.RunEmit(rest[1:], os.Stdin, os.Stdout)
	case "version":
		fmt.Println(Version)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", rest[0])
		fs.Usage()
		return 2
	}
}
