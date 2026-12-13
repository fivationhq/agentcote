package cmd

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"agentcote/cli/internal/harness"
)

// RunSetupHarness implements `cote setup-harness --harness <antigravity|claude-code|codex|all> [--disable]`.
func RunSetupHarness(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup-harness", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hFlag := fs.String("harness", "", "harness to set up or disable (antigravity, claude-code, codex, all)")
	disableFlag := fs.Bool("disable", false, "disable the plugin/skill for the specified harness")
	setUsage(fs,
		"cote setup-harness --harness <antigravity|claude-code|codex|all> [--disable]",
		"Install or disable the monitor-only project-ops skill or Claude Code plugin.",
		"  cote setup-harness --harness claude-code\n  cote setup-harness --harness claude-code --disable\n  cote setup-harness --harness all",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	h := strings.TrimSpace(*hFlag)
	if h == "" {
		fmt.Fprintln(stderr, "error: --harness is required (antigravity, claude-code, codex, or all)")
		return 2
	}
	low := strings.ToLower(h)
	if *disableFlag {
		if err := harness.Disable(h); err != nil {
			fmt.Fprintf(stderr, "error: disable harness %s: %v\n", h, err)
			return 1
		}
		fmt.Fprintf(stdout, "Disabled harness %q.\n", h)
		if low == "claude-code" || low == "all" {
			fmt.Fprintln(stdout, "Tip: in any already-open Claude Code session, run /reload-plugins (or restart Claude Code) to apply plugin changes.")
		}
		return 0
	}
	if err := harness.Install(h); err != nil {
		fmt.Fprintf(stderr, "error: setup-harness %s: %v\n", h, err)
		return 1
	}
	fmt.Fprintf(stdout, "Configured harness %q.\n", h)
	if low == "claude-code" || low == "all" {
		fmt.Fprintln(stdout, "Tip: in any already-open Claude Code session, run /reload-plugins (or restart Claude Code) to activate the new hooks.")
	}
	return 0
}
