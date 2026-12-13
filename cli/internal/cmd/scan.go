package cmd

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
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

type scannedRepo struct {
	Path      string
	Name      string
	Key       string
	Workspace string
	Matched   bool
}

// RunScan implements `cote scan [dir] [--harness H] [--depth 2] [--register] [--profile P]`.
func RunScan(args []string, stdout, stderr io.Writer) int {
	fsFlags := flag.NewFlagSet("scan", flag.ContinueOnError)
	fsFlags.SetOutput(stderr)
	harnessFlag := fsFlags.String("harness", "claude-code", "harness name")
	depthFlag := fsFlags.Int("depth", 2, "maximum directory depth to scan")
	registerFlag := fsFlags.Bool("register", false, "register matched repositories with the hub")
	profileFlag := fsFlags.String("profile", "", "profile name")
	setUsage(fsFlags,
		"cote scan [dir] [--harness <name>] [--depth <n>] [--register] [--profile <name>]",
		"Discover local git repositories and optionally register matched ones with AgentCote.",
		"  cote scan .\n  cote scan --harness antigravity --register ~/src",
	)

	if done, code := parseFlags(fsFlags, args); done {
		return code
	}
	h := strings.TrimSpace(*harnessFlag)
	if h == "" {
		h = "claude-code"
	}
	maxDepth := *depthFlag
	if maxDepth < 1 {
		maxDepth = 1
	}

	root := "."
	if fsFlags.NArg() > 0 {
		root = fsFlags.Arg(0)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		fmt.Fprintf(stderr, "error: resolve path: %v\n", err)
		return 1
	}

	ruleList, err := rules.LoadDefault()
	if err != nil {
		fmt.Fprintf(stderr, "error: load rules: %v\n", err)
		return 1
	}

	repos, err := discoverGitRepos(absRoot, maxDepth, ruleList)
	if err != nil {
		fmt.Fprintf(stderr, "error: scan %s: %v\n", absRoot, err)
		return 1
	}
	if len(repos) == 0 {
		fmt.Fprintf(stdout, "No git repositories found under %s (depth %d).\n", absRoot, maxDepth)
		return 0
	}

	if !*registerFlag {
		for _, r := range repos {
			ws := r.Workspace
			if !r.Matched {
				ws = "ask"
			}
			fmt.Fprintf(stdout, "%-24s  %-12s  %s\n", r.Name, ws, r.Key)
		}
		fmt.Fprintf(stdout, "\nFound %d repo(s). Re-run with --register to upsert matched projects.\n", len(repos))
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
	client := coteclient.New(profile.HubURL, 2*time.Second)

	registered := 0
	skipped := 0
	for _, r := range repos {
		if !r.Matched {
			fmt.Fprintf(stdout, "skip %-20s (workspace: ask)\n", r.Name)
			skipped++
			continue
		}
		node, ok := profile.FindNode(h, r.Workspace)
		if !ok {
			fmt.Fprintf(stdout, "skip %-20s (not enrolled for workspace %s)\n", r.Name, r.Workspace)
			skipped++
			continue
		}
		pw, err := secrets.Load(h + "/" + node.NodeID)
		if err != nil {
			fmt.Fprintf(stderr, "error: load secret for %s: %v\n", r.Workspace, err)
			return 1
		}
		tok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err != nil {
			fmt.Fprintf(stderr, "error: auth %s: %v\n", r.Workspace, err)
			return 1
		}
		proj := coteclient.Project{
			Key:    r.Key,
			Title:  r.Name,
			Status: "Registered via cote scan",
		}
		_, err = client.UpsertProject(tok, proj)
		if errors.Is(err, coteclient.ErrUnauthorized) {
			client.InvalidateToken(node.NodeID)
			tok, err = client.AuthNodeFor(node.NodeID, node.Identity, pw)
			if err == nil {
				_, err = client.UpsertProject(tok, proj)
			}
		}
		if err != nil {
			fmt.Fprintf(stderr, "error: register %s: %v\n", r.Name, err)
			return 1
		}
		fmt.Fprintf(stdout, "✓ %s → workspace %s (%s)\n", r.Name, node.WorkspaceName, r.Key)
		registered++
	}
	fmt.Fprintf(stdout, "\nRegistered %d project(s), skipped %d.\n", registered, skipped)
	return 0
}

func discoverGitRepos(absRoot string, maxDepth int, ruleList []rules.Rule) ([]scannedRepo, error) {
	var repos []scannedRepo
	err := filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		name := d.Name()
		if path != absRoot && (name == ".git" || name == "node_modules" || name == "vendor") {
			return filepath.SkipDir
		}

		rel, err := filepath.Rel(absRoot, path)
		if err != nil {
			return nil
		}
		depth := 0
		if rel != "." {
			depth = strings.Count(filepath.ToSlash(rel), "/") + 1
		}
		if depth > maxDepth {
			return filepath.SkipDir
		}

		if _, err := os.Stat(filepath.Join(path, ".git")); err == nil {
			key, kErr := projectkey.Key(path)
			if kErr != nil {
				key = "path:" + path
			}
			remote := projectkey.Remote(path)
			ws, ok := rules.Resolve(ruleList, path, remote)
			repos = append(repos, scannedRepo{
				Path:      path,
				Name:      filepath.Base(path),
				Key:       key,
				Workspace: ws,
				Matched:   ok,
			})
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(repos, func(i, j int) bool {
		return repos[i].Name < repos[j].Name
	})
	return repos, nil
}
