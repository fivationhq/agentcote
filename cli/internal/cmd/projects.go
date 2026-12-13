package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/secrets"
)

// ProjectSummary is a workspace-annotated project entry for `cote projects`.
type ProjectSummary struct {
	Workspace string `json:"workspace"`
	Key       string `json:"key"`
	Title     string `json:"title"`
	Goal      string `json:"goal,omitempty"`
	Status    string `json:"status,omitempty"`
	Env       string `json:"env,omitempty"`
}

// RunProjects implements `cote projects [--harness H] [--profile P] [--json]`.
func RunProjects(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("projects", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	profileFlag := fs.String("profile", "", "profile name")
	jsonOut := fs.Bool("json", false, "output JSON")
	setUsage(fs,
		"cote projects [--harness <name>] [--profile <name>] [--json]",
		"List active projects across all workspaces enrolled for this harness.",
		"  cote projects --harness claude-code\n  cote projects --harness antigravity --json",
	)

	if done, code := parseFlags(fs, args); done {
		return code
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
	h := resolveHarness(profile, *harnessFlag, "")

	prefix := h + "/"
	var nodes []config.NodeRef
	for k, n := range profile.Nodes {
		if strings.HasPrefix(k, prefix) {
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		fmt.Fprintf(stderr, "error: no enrolled workspaces for harness %q (run `cote enroll --harness %s`)\n", h, h)
		return 1
	}
	sort.Slice(nodes, func(i, j int) bool {
		return nodes[i].WorkspaceName < nodes[j].WorkspaceName
	})

	client := coteclient.New(profile.HubURL, 2*time.Second)
	var summaries []ProjectSummary

	for _, node := range nodes {
		pw, err := secrets.Load(h + "/" + node.NodeID)
		if err != nil {
			fmt.Fprintf(stderr, "error: load secret for %s: %v\n", node.WorkspaceName, err)
			return 1
		}
		tok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err != nil {
			fmt.Fprintf(stderr, "error: auth %s: %v\n", node.WorkspaceName, err)
			return 1
		}
		records, err := client.ListProjects(tok)
		if errors.Is(err, coteclient.ErrUnauthorized) {
			client.InvalidateToken(node.NodeID)
			tok, err = client.AuthNodeFor(node.NodeID, node.Identity, pw)
			if err == nil {
				records, err = client.ListProjects(tok)
			}
		}
		if err != nil {
			fmt.Fprintf(stderr, "error: list projects for %s: %v\n", node.WorkspaceName, err)
			return 1
		}
		for _, rec := range records {
			if rec.Archived {
				continue
			}
			summaries = append(summaries, ProjectSummary{
				Workspace: node.WorkspaceName,
				Key:       rec.Key,
				Title:     rec.Title,
				Goal:      rec.Goal,
				Status:    rec.Status,
				Env:       rec.Env,
			})
		}
	}

	if *jsonOut {
		if summaries == nil {
			summaries = []ProjectSummary{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(summaries)
		return 0
	}

	if len(summaries) == 0 {
		fmt.Fprintln(stdout, "No active projects found.")
		return 0
	}
	for _, s := range summaries {
		if s.Status != "" {
			fmt.Fprintf(stdout, "[%s] %s — %s\n", s.Workspace, s.Title, s.Status)
		} else {
			fmt.Fprintf(stdout, "[%s] %s (%s)\n", s.Workspace, s.Title, s.Key)
		}
	}
	return 0
}
