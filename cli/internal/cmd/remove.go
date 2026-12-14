package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

// RunRemove implements `cote remove` (alias `cote unregister`).
// It archives the project on AgentCote (ending any active sessions, preserving
// history) and silences local hooks for the current directory via rules.yaml
// (or a local .cote-disable file when --local-disable is passed).
func RunRemove(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("remove", flag.ContinueOnError)
	fs.SetOutput(stderr)
	keyFlag := fs.String("key", "", "project key to unregister (defaults to current directory)")
	workspaceFlag := fs.String("workspace", "", "target workspace name (overrides rules.yaml)")
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	profileFlag := fs.String("profile", "", "profile name")
	keepHooks := fs.Bool("keep-hooks", false, "do not add a local ignore rule or .cote-disable file")
	localDisable := fs.Bool("local-disable", false, "write a .cote-disable file in the current directory instead of adding a rules.yaml ignore rule")
	dryRun := fs.Bool("dry-run", false, "preview what would be archived and silenced without making changes")
	setUsage(fs,
		"cote remove [--key <key>] [--workspace <name>] [--harness <name>] [--keep-hooks] [--local-disable] [--dry-run] [--profile <name>]",
		"Unregister the current project: archive it on AgentCote (ending active sessions) and silence local hooks for this repo.",
		"  cote remove\n  cote unregister --local-disable\n  cote remove --dry-run\n  cote remove --key github.com/acme/demo-api --workspace Acme --keep-hooks",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "error: getwd: %v\n", err)
		return 1
	}

	explicitKey := strings.TrimSpace(*keyFlag)
	key := explicitKey
	remote := ""
	if key == "" {
		key, err = projectkey.Key(cwd)
		if err != nil {
			fmt.Fprintf(stderr, "error: project key: %v\n", err)
			return 1
		}
		remote = projectkey.Remote(cwd)
	}

	if hl := ResolveHeadless(); hl.Active {
		if *dryRun {
			fmt.Fprintln(stdout, "Dry run — would unregister (headless):")
			fmt.Fprintf(stdout, "  Project key: %s\n", key)
			fmt.Fprintf(stdout, "  Hub archive: %s (%s mode)\n", hl.HubURL, hl.AuthMode)
			return 0
		}
		client := coteclient.New(hl.HubURL, 5*time.Second)
		res, err := client.ArchiveProject(hl.Token, key)
		if err != nil {
			fmt.Fprintf(stderr, "error: archive project: %v\n", err)
			return 1
		}
		if res.Found {
			fmt.Fprintf(stdout, "✓ Archived %s (ended %d active session(s))\n", key, res.SessionsEnded)
		} else {
			fmt.Fprintf(stdout, "○ Project %s was not registered on AgentCote\n", key)
		}
		_ = os.Remove(lastSessionPath(key))
		return 0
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

	wsTarget := strings.TrimSpace(*workspaceFlag)
	h := resolveHarness(profile, *harnessFlag, wsTarget)

	ruleList, err := rules.LoadDefault()
	if err != nil {
		fmt.Fprintf(stderr, "error: load rules: %v\n", err)
		return 1
	}

	type nodeTarget struct {
		harness string
		ref     config.NodeRef
	}
	var targets []nodeTarget

	if wsTarget != "" {
		n, ok := profile.FindNode(h, wsTarget)
		if !ok {
			fmt.Fprintf(stderr, "error: workspace %q is not enrolled for harness %q\n", wsTarget, h)
			return 1
		}
		targets = append(targets, nodeTarget{harness: h, ref: n})
	} else {
		if explicitKey == "" {
			if ws, ok := rules.Resolve(ruleList, projectkey.ResolveDir(cwd), remote); ok {
				if n, found := profile.FindNode(h, ws); found {
					targets = append(targets, nodeTarget{harness: h, ref: n})
				}
			}
		}
		if len(targets) == 0 {
			// Check all enrolled workspaces for the selected harness (or all harnesses if none match).
			prefix := h + "/"
			keys := make([]string, 0, len(profile.Nodes))
			for k := range profile.Nodes {
				if strings.HasPrefix(k, prefix) {
					keys = append(keys, k)
				}
			}
			if len(keys) == 0 {
				for k := range profile.Nodes {
					keys = append(keys, k)
				}
			}
			sort.Strings(keys)
			seenWS := map[string]struct{}{}
			for _, k := range keys {
				ref := profile.Nodes[k]
				wsKey := ref.WorkspaceID
				if wsKey == "" {
					wsKey = ref.WorkspaceName
				}
				if _, dup := seenWS[wsKey]; dup {
					continue
				}
				seenWS[wsKey] = struct{}{}
				th := h
				if idx := strings.IndexByte(k, '/'); idx > 0 {
					th = k[:idx]
				}
				targets = append(targets, nodeTarget{harness: th, ref: ref})
			}
		}
	}

	silenceLocal := !*keepHooks && explicitKey == ""
	silencePattern := remote
	if silencePattern == "" {
		silencePattern = cwd
	}

	if *dryRun {
		fmt.Fprintln(stdout, "Dry run — would unregister:")
		fmt.Fprintf(stdout, "  Project key: %s\n", key)
		if len(targets) == 0 {
			fmt.Fprintln(stdout, "  Hub archive: skipped (no enrolled nodes)")
		} else {
			wsNames := make([]string, 0, len(targets))
			for _, t := range targets {
				wsNames = append(wsNames, t.ref.WorkspaceName)
			}
			fmt.Fprintf(stdout, "  Hub archive: check & archive in workspace(s): %s\n", strings.Join(wsNames, ", "))
		}
		if silenceLocal {
			if *localDisable {
				fmt.Fprintf(stdout, "  Local hooks: create %s\n", filepath.Join(cwd, ".cote-disable"))
			} else {
				fmt.Fprintf(stdout, "  Local hooks: prepend %q -> ignore in %s\n", silencePattern, filepath.Join(config.ConfigDir(), "rules.yaml"))
			}
		} else {
			fmt.Fprintln(stdout, "  Local hooks: unchanged")
		}
		fmt.Fprintf(stdout, "  Local state: remove %s (if present)\n", lastSessionPath(key))
		return 0
	}

	client := coteclient.New(profile.HubURL, 5*time.Second)
	archivedCount := 0
	for _, t := range targets {
		pw, err := secrets.Load(t.harness + "/" + t.ref.NodeID)
		if err != nil {
			fmt.Fprintf(stderr, "warning: could not load secret for %s (%s): %v\n", t.ref.WorkspaceName, t.ref.NodeID, err)
			continue
		}
		token, err := client.AuthNodeFor(t.ref.NodeID, t.ref.Identity, pw)
		if err != nil {
			fmt.Fprintf(stderr, "error: authenticate node %s: %v\n", t.ref.WorkspaceName, err)
			return 1
		}
		res, err := client.ArchiveProject(token, key)
		if errors.Is(err, coteclient.ErrUnauthorized) {
			client.InvalidateToken(t.ref.NodeID)
			token, err = client.AuthNodeFor(t.ref.NodeID, t.ref.Identity, pw)
			if err == nil {
				res, err = client.ArchiveProject(token, key)
			}
		}
		if err != nil {
			fmt.Fprintf(stderr, "error: archive project in %s: %v\n", t.ref.WorkspaceName, err)
			return 1
		}
		if res.Found {
			archivedCount++
			fmt.Fprintf(stdout, "✓ Archived %s in workspace %s (ended %d active session(s))\n", key, t.ref.WorkspaceName, res.SessionsEnded)
		}
	}
	if archivedCount == 0 {
		fmt.Fprintf(stdout, "○ Project %s was not registered on AgentCote (nothing to archive on hub)\n", key)
	}

	if silenceLocal {
		if *localDisable {
			disablePath := filepath.Join(cwd, ".cote-disable")
			if err := os.WriteFile(disablePath, []byte("# Silences AgentCote hooks in this directory\n"), 0600); err != nil {
				fmt.Fprintf(stderr, "error: write %s: %v\n", disablePath, err)
				return 1
			}
			fmt.Fprintf(stdout, "✓ Silenced local hooks via %s\n", disablePath)
		} else {
			rulesPath, err := prependIgnoreRule(silencePattern)
			if err != nil {
				fmt.Fprintf(stderr, "error: update %s: %v\n", rulesPath, err)
				return 1
			}
			fmt.Fprintf(stdout, "✓ Silenced local hooks: added %q -> ignore to %s\n", silencePattern, rulesPath)
		}
	}

	_ = os.Remove(lastSessionPath(key))

	fmt.Fprintln(stdout, "Hint: to re-register later, remove the ignore rule (or .cote-disable) and run `cote add --title \"...\"`. To delete history permanently, open Project settings in the web dashboard.")
	return 0
}
