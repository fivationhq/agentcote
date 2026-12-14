package cmd

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
)

// RunLink implements `cote link <subdir>`: writes a local .cote.yaml anchor
// in the current workspace folder pointing to a nested repository/directory.
func RunLink(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("link", flag.ContinueOnError)
	fs.SetOutput(stderr)
	setUsage(fs,
		"cote link <subdir>",
		"Link this parent workspace folder to a nested project directory by writing .cote.yaml (root: <subdir>).",
		"  cote link handoff/agent-hub\n  cote link packages/api",
	)
	if done, code := parseFlags(fs, args); done {
		return code
	}
	if fs.NArg() != 1 {
		fmt.Fprintln(stderr, "error: expected exactly one subdirectory argument (e.g. `cote link handoff/agent-hub`)")
		return 2
	}
	rawSub := strings.TrimSpace(fs.Arg(0))
	if rawSub == "" {
		fmt.Fprintln(stderr, "error: subdirectory cannot be empty")
		return 2
	}
	if filepath.IsAbs(rawSub) {
		fmt.Fprintln(stderr, "error: subdirectory must be relative to the current directory")
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "error: getwd: %v\n", err)
		return 1
	}
	absCwd, err := filepath.Abs(cwd)
	if err != nil {
		fmt.Fprintf(stderr, "error: abs cwd: %v\n", err)
		return 1
	}
	realCwd := absCwd
	if r, err := filepath.EvalSymlinks(absCwd); err == nil {
		realCwd = r
	}

	target := filepath.Clean(filepath.Join(realCwd, filepath.FromSlash(rawSub)))
	realTarget := target
	if r, err := filepath.EvalSymlinks(target); err == nil {
		realTarget = r
	}
	rel, err := filepath.Rel(realCwd, realTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		fmt.Fprintln(stderr, "error: target directory must be inside the current directory")
		return 2
	}
	info, err := os.Stat(realTarget)
	if err != nil || !info.IsDir() {
		fmt.Fprintf(stderr, "error: %q is not an existing directory\n", rawSub)
		return 1
	}

	slashRel := filepath.ToSlash(rel)
	anchorPath := filepath.Join(realCwd, projectkey.AnchorFile)
	content := fmt.Sprintf("root: %s\n", slashRel)
	if err := os.WriteFile(anchorPath, []byte(content), 0644); err != nil {
		fmt.Fprintf(stderr, "error: write %s: %v\n", anchorPath, err)
		return 1
	}

	key, _ := projectkey.Key(realCwd)
	remote := projectkey.Remote(realCwd)
	fmt.Fprintf(stdout, "✓ Linked %s → %s (wrote %s)\n", realCwd, slashRel, projectkey.AnchorFile)
	if key != "" {
		fmt.Fprintf(stdout, "  Project key: %s\n", key)
	}
	if ruleList, err := rules.LoadDefault(); err == nil {
		ws, status, _ := rules.ResolveMatch(ruleList, realTarget, remote)
		if status == rules.StatusMatched {
			fmt.Fprintf(stdout, "  Workspace:   %s (matched rules.yaml)\n", ws)
		} else {
			matchHint := remote
			if matchHint == "" {
				matchHint = realTarget
			}
			fmt.Fprintf(stdout, "  Workspace:   unmatched (%s) — run `cote add` inside %s or `cote rules add --match %q --workspace <name>`\n", status, slashRel, matchHint)
		}
	}
	return 0
}
