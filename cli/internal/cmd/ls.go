package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"sort"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/secrets"
)

// RunLs implements `cote ls [--workspace <name>] [--profile <name>] [--harness <name>] [--json]`.
func RunLs(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("ls", flag.ContinueOnError)
	fs.SetOutput(stderr)
	workspaceFlag := fs.String("workspace", "", "filter sessions by workspace name or id")
	profileFlag := fs.String("profile", "", "profile name")
	harnessFlag := fs.String("harness", "", "harness name (when falling back to node auth)")
	jsonOut := fs.Bool("json", false, "output machine-readable JSON")
	setUsage(fs,
		"cote ls [--workspace <name>] [--profile <name>] [--harness <name>] [--json]",
		"List active AgentCote sessions across projects (uses saved owner token if present, else enrolled node auth).",
		"  cote ls\n  cote ls --workspace Acme\n  cote ls --json",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	sessions, err := fetchActiveSessions(*profileFlag, *harnessFlag, strings.TrimSpace(*workspaceFlag))
	if err != nil {
		debuglog.Logf("ls", "error: %v", err)
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if *jsonOut {
		if sessions == nil {
			sessions = []coteclient.SessionSummary{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(sessions)
		return 0
	}

	printSessionsTable(stdout, sessions, time.Now().UTC())
	return 0
}

// RunWatch implements `cote watch [--interval 5s] [--workspace <name>] [--profile <name>] [--harness <name>]`.
func RunWatch(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(stderr)
	intervalFlag := fs.Duration("interval", 5*time.Second, "refresh interval (minimum 1s)")
	workspaceFlag := fs.String("workspace", "", "filter sessions by workspace name or id")
	profileFlag := fs.String("profile", "", "profile name")
	harnessFlag := fs.String("harness", "", "harness name (when falling back to node auth)")
	setUsage(fs,
		"cote watch [--interval 5s] [--workspace <name>] [--profile <name>] [--harness <name>]",
		"Continuously refresh `cote ls` on an interval until Ctrl-C.",
		"  cote watch\n  cote watch --interval 3s --workspace Acme",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	interval := *intervalFlag
	if interval < time.Second {
		interval = time.Second
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	return runWatchLoop(ctx, interval, *profileFlag, *harnessFlag, strings.TrimSpace(*workspaceFlag), stdout, stderr)
}

func runWatchLoop(ctx context.Context, interval time.Duration, profileFlag, harnessFlag, workspace string, stdout, stderr io.Writer) int {
	render := func(first bool) {
		sessions, err := fetchActiveSessions(profileFlag, harnessFlag, workspace)
		if !first {
			fmt.Fprintln(stdout, "")
		}
		fmt.Fprintf(stdout, "AgentCote sessions (%s, refreshing every %s — Ctrl-C to stop)\n", time.Now().Format("15:04:05"), interval)
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return
		}
		printSessionsTable(stdout, sessions, time.Now().UTC())
	}

	render(true)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return 0
		case <-ticker.C:
			render(false)
		}
	}
}

func fetchActiveSessions(profileFlag, harnessFlag, workspaceFilter string) ([]coteclient.SessionSummary, error) {
	if hl := ResolveHeadless(); hl.Active {
		client := newCoteClient(hl.HubURL, 5*time.Second, hl.ModeCap)
		return client.ListSessions(hl.Token, workspaceFilter)
	}

	cfg, err := config.Load()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}
	profileName := resolveProfileName(cfg, profileFlag)
	profile, err := cfg.Active(profileFlag)
	if err != nil {
		return nil, err
	}

	client := newCoteClient(profile.HubURL, 5*time.Second, profile.ModeCap)

	// 1. Prefer saved owner JWT if present (returns all workspaces).
	if ownerTok, err := secrets.Load(ownerSecretKey(profileName)); err == nil && strings.TrimSpace(ownerTok) != "" {
		sessions, err := client.ListSessions(strings.TrimSpace(ownerTok), workspaceFilter)
		if err == nil {
			debuglog.Logf("ls", "fetched %d session(s) via owner token profile=%s", len(sessions), profileName)
			return sessions, nil
		}
		if !errors.Is(err, coteclient.ErrUnauthorized) {
			return nil, err
		}
		debuglog.Logf("ls", "owner token unauthorized; falling back to node auth")
	}

	// 2. Fall back to enrolled node auth (one node per workspace).
	h := resolveHarness(profile, harnessFlag, workspaceFilter)
	var nodes []config.NodeRef
	seenWS := map[string]struct{}{}
	keys := make([]string, 0, len(profile.Nodes))
	for k := range profile.Nodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		ref := profile.Nodes[k]
		if !strings.HasPrefix(k, h+"/") {
			continue
		}
		if workspaceFilter != "" && !strings.EqualFold(ref.WorkspaceName, workspaceFilter) && ref.WorkspaceID != workspaceFilter {
			continue
		}
		if _, dup := seenWS[ref.WorkspaceID]; dup {
			continue
		}
		seenWS[ref.WorkspaceID] = struct{}{}
		nodes = append(nodes, ref)
	}
	if len(nodes) == 0 {
		// Fallback across any harness if preferred harness wasn't enrolled for the workspace.
		for _, k := range keys {
			ref := profile.Nodes[k]
			if workspaceFilter != "" && !strings.EqualFold(ref.WorkspaceName, workspaceFilter) && ref.WorkspaceID != workspaceFilter {
				continue
			}
			if _, dup := seenWS[ref.WorkspaceID]; dup {
				continue
			}
			seenWS[ref.WorkspaceID] = struct{}{}
			nodes = append(nodes, ref)
		}
	}
	if len(nodes) == 0 {
		return nil, errors.New("no owner login or enrolled node found; run `cote owner-login --code <XXXX-XXXX>` or `cote enroll`")
	}

	seenSess := map[string]struct{}{}
	var out []coteclient.SessionSummary
	for _, n := range nodes {
		nodeHarness := h
		for k, ref := range profile.Nodes {
			if ref.NodeID == n.NodeID {
				if parts := strings.SplitN(k, "/", 2); len(parts) == 2 {
					nodeHarness = parts[0]
				}
				break
			}
		}
		pw, err := secrets.Load(nodeHarness + "/" + n.NodeID)
		if err != nil {
			continue
		}
		tok, err := client.AuthNodeFor(n.NodeID, n.Identity, pw)
		if err != nil {
			return nil, fmt.Errorf("auth node %s: %w", n.NodeID, err)
		}
		items, err := client.ListSessions(tok, workspaceFilter)
		if errors.Is(err, coteclient.ErrUnauthorized) {
			client.InvalidateToken(n.NodeID)
			tok, err = client.AuthNodeFor(n.NodeID, n.Identity, pw)
			if err == nil {
				items, err = client.ListSessions(tok, workspaceFilter)
			}
		}
		if err != nil {
			return nil, err
		}
		for _, s := range items {
			if _, dup := seenSess[s.ID]; dup {
				continue
			}
			seenSess[s.ID] = struct{}{}
			out = append(out, s)
		}
	}
	debuglog.Logf("ls", "fetched %d session(s) via node auth", len(out))
	return out, nil
}

func printSessionsTable(w io.Writer, sessions []coteclient.SessionSummary, now time.Time) {
	if len(sessions) == 0 {
		fmt.Fprintln(w, "No active sessions.")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	fmt.Fprintln(tw, "SESSION\tPROJECT\tSTATE\tHARNESS\tMACHINE\tAGE\tOPEN QUESTION")
	for _, s := range sessions {
		proj := strings.TrimSpace(s.ProjectTitle)
		if proj == "" {
			proj = strings.TrimSpace(s.ProjectKey)
		}
		if proj == "" {
			proj = "-"
		}
		machine := strings.TrimSpace(s.NodeLabel)
		if machine == "" {
			machine = strings.TrimSpace(s.Machine)
		}
		if machine == "" {
			machine = "-"
		}
		age := formatSessionAge(s.LastEventAt, now)
		openQ := formatOpenRequest(s.OpenRequest)
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n",
			truncateField(s.ID, 40),
			truncateField(proj, 28),
			truncateField(s.State, 20),
			truncateField(s.Harness, 20),
			truncateField(machine, 20),
			truncateField(age, 30),
			truncateField(openQ, 48),
		)
	}
	_ = tw.Flush()
}

func formatSessionAge(ts string, now time.Time) string {
	s := strings.TrimSpace(ts)
	if s == "" {
		return "-"
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.000Z",
		"2006-01-02 15:04:05Z",
	}
	var parsed time.Time
	var ok bool
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			parsed = t
			ok = true
			break
		}
	}
	if !ok {
		return s
	}
	d := now.Sub(parsed)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd", int(d.Hours()/24))
	}
}

func formatOpenRequest(v any) string {
	if v == nil {
		return "-"
	}
	switch x := v.(type) {
	case string:
		if strings.TrimSpace(x) == "" {
			return "-"
		}
		return strings.TrimSpace(x)
	case map[string]any:
		for _, k := range []string{"prompt", "question", "text", "summary", "title"} {
			if raw, ok := x[k]; ok {
				if str, ok := raw.(string); ok && strings.TrimSpace(str) != "" {
					return strings.TrimSpace(str)
				}
			}
		}
		return "open"
	default:
		return "-"
	}
}

// truncateField makes text from the hub safe to print on one line of a table.
func truncateField(s string, max int) string {
	s = SanitizePeerText(s)
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\n", " "), "\t", " ")
	r := []rune(s)
	if len(r) <= max || max <= 1 {
		return s
	}
	return string(r[:max-1]) + "…"
}
