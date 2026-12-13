package cmd

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"agentcote/cli/internal/harness"
)

// RunSetupHarness implements `cote setup-harness --harness <antigravity|claude-code|codex|all>`.
func RunSetupHarness(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("setup-harness", flag.ContinueOnError)
	fs.SetOutput(stderr)
	hFlag := fs.String("harness", "", "harness to set up (antigravity, claude-code, codex, all)")
	setUsage(fs,
		"cote setup-harness --harness <antigravity|claude-code|codex|all>",
		"Install the monitor-only project-ops skill or Claude Code plugin.",
		"  cote setup-harness --harness antigravity\n  cote setup-harness --harness all",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	h := strings.TrimSpace(*hFlag)
	if h == "" {
		fmt.Fprintln(stderr, "error: --harness is required (antigravity, claude-code, codex, or all)")
		return 2
	}
	if err := harness.Install(h); err != nil {
		fmt.Fprintf(stderr, "error: setup-harness %s: %v\n", h, err)
		return 1
	}
	fmt.Fprintf(stdout, "Configured harness %q.\n", h)
	return 0
}
