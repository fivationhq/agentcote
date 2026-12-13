package cmd

import (
	"errors"
	"flag"
	"fmt"
	"strings"
)

// setUsage configures a consistent self-documenting Usage + Flags + Examples
// help block for a subcommand.
func setUsage(fs *flag.FlagSet, usage, desc, examples string) {
	fs.Usage = func() {
		w := fs.Output()
		fmt.Fprintf(w, "Usage: %s\n", usage)
		if desc != "" {
			fmt.Fprintf(w, "\n%s\n", desc)
		}
		fmt.Fprintln(w, "\nFlags:")
		fs.PrintDefaults()
		if examples != "" {
			fmt.Fprintf(w, "\nExamples:\n%s\n", strings.TrimRight(examples, "\n"))
		}
	}
}

// parseFlags parses flags and returns (true, 0) on --help/-h, (true, 2) on
// parse errors, or (false, 0) to continue execution.
func parseFlags(fs *flag.FlagSet, args []string) (bool, int) {
	err := fs.Parse(args)
	if err == nil {
		return false, 0
	}
	if errors.Is(err, flag.ErrHelp) {
		return true, 0
	}
	return true, 2
}

// parseCSVWorkspaces splits a comma-separated workspace list, trims items,
// deduplicates case-insensitively, and returns the cleaned slice.
func parseCSVWorkspaces(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := map[string]struct{}{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, name)
	}
	return out
}
