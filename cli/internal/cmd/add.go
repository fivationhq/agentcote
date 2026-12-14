package cmd

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

// RunAdd implements `cote add --title T --goal G --status S [--harness claude-code] [--profile P]`.
func RunAdd(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runAddWithIO(args, stdin, stdinIsTTY(), stdout, stderr)
}

func stdinIsTTY() bool {
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return (info.Mode() & os.ModeCharDevice) != 0
}

func runAddWithIO(args []string, stdin io.Reader, isTTY bool, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("add", flag.ContinueOnError)
	fs.SetOutput(stderr)
	title := fs.String("title", "", "project title")
	goal := fs.String("goal", "", "project goal")
	status := fs.String("status", "", "initial project status")
	workspaceFlag := fs.String("workspace", "", "target workspace name (overrides rules.yaml)")
	noSaveRule := fs.Bool("no-save-rule", false, "do not automatically add a matching rule to rules.yaml when unmatched")
	harness := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote add --title <title> [--goal <goal>] [--status <status>] [--workspace <name>] [--harness <name>] [--profile <name>]",
		"Register the current directory as a project in AgentCote.",
		"  cote add --title \"Demo API\" --goal \"Core service\" --status \"Initial setup\"\n  cote add --workspace Acme --harness antigravity --title \"Demo API\"",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	t := strings.TrimSpace(*title)
	if t == "" {
		fmt.Fprintln(stderr, "error: --title is required")
		return 2
	}

	cwd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "error: getwd: %v\n", err)
		return 1
	}
	key, err := projectkey.Key(cwd)
	if err != nil {
		fmt.Fprintf(stderr, "error: project key: %v\n", err)
		return 1
	}
	remote := projectkey.Remote(cwd)

	if hl := ResolveHeadless(); hl.Active {
		client := newCoteClient(hl.HubURL, 5*time.Second, hl.ModeCap)
		proj := coteclient.Project{
			Key:    key,
			Title:  t,
			Goal:   strings.TrimSpace(*goal),
			Status: strings.TrimSpace(*status),
		}
		if _, err := client.UpsertProject(hl.Token, proj); err != nil {
			debuglog.Logf("add", "headless upsert failed: %v", err)
			fmt.Fprintf(stderr, "error: upsert project: %v\n", err)
			return 1
		}
		wsLabel := hl.Workspace
		if wsLabel == "" {
			wsLabel = "headless (" + hl.AuthMode + ")"
		}
		debuglog.Logf("add", "headless ok project=%s workspace=%s", key, wsLabel)
		fmt.Fprintf(stdout, "✓ Project %q → workspace %s\n", t, wsLabel)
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
	h := resolveHarness(profile, *harness, strings.TrimSpace(*workspaceFlag))

	ruleList, err := rules.LoadDefault()
	if err != nil {
		fmt.Fprintf(stderr, "error: load rules: %v\n", err)
		return 1
	}
	resolvedWS, ruleStatus, ruleMode := rules.ResolveMatch(ruleList, projectkey.ResolveDir(cwd), remote)

	workspace := strings.TrimSpace(*workspaceFlag)
	ok := workspace != ""
	if !ok {
		if ruleStatus == rules.StatusIgnore {
			rulesPath := filepath.Join(config.ConfigDir(), "rules.yaml")
			fmt.Fprintf(stderr, "error: this directory is ignored by %s (remove the ignore rule or pass --workspace <name> to re-register)\n", rulesPath)
			return 1
		}
		workspace = resolvedWS
		ok = ruleStatus == rules.StatusMatched
	}
	if !ok {
		rulesPath := filepath.Join(config.ConfigDir(), "rules.yaml")
		if !isTTY {
			fmt.Fprintf(stderr, "error: no workspace matched and stdin is not a TTY; add a rule to %s\n", rulesPath)
			return 1
		}
		choices := enrolledWorkspaces(profile, h)
		if len(choices) == 0 {
			fmt.Fprintf(stderr, "error: no enrolled workspaces found; run `cote enroll --harness %s` or configure %s\n", h, rulesPath)
			return 1
		}
		fmt.Fprintln(stdout, "Select workspace:")
		for i, name := range choices {
			fmt.Fprintf(stdout, "  %d) %s\n", i+1, name)
		}
		fmt.Fprintf(stdout, "Choice [1-%d]: ", len(choices))
		reader := bufio.NewReader(stdin)
		line, err := reader.ReadString('\n')
		if err != nil && len(strings.TrimSpace(line)) == 0 {
			fmt.Fprintf(stderr, "error: failed to read workspace selection: %v\n", err)
			return 1
		}
		idx, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || idx < 1 || idx > len(choices) {
			fmt.Fprintf(stderr, "error: invalid workspace choice %q\n", strings.TrimSpace(line))
			return 1
		}
		workspace = choices[idx-1]
	}

	node, ok := profile.FindNode(h, workspace)
	if !ok {
		enrollArgs := []string{"--harness", h, "--workspaces", workspace}
		if *profileFlag != "" {
			enrollArgs = append(enrollArgs, "--profile", *profileFlag)
		}
		if code := RunEnroll(enrollArgs, stdout, stderr); code != 0 {
			return code
		}
		cfg, err = config.Load()
		if err != nil {
			fmt.Fprintf(stderr, "error: reload config: %v\n", err)
			return 1
		}
		profile, err = cfg.Active(*profileFlag)
		if err != nil {
			fmt.Fprintf(stderr, "error: active profile: %v\n", err)
			return 1
		}
		node, ok = profile.FindNode(h, workspace)
		if !ok {
			fmt.Fprintf(stderr, "error: workspace %q was not approved during enrollment\n", workspace)
			return 1
		}
	}

	pw, err := secrets.Load(h + "/" + node.NodeID)
	if err != nil {
		fmt.Fprintf(stderr, "error: load secret: %v\n", err)
		return 1
	}

	effMode := rules.EffectiveMode(ruleMode, profile.ModeCap)
	client := newCoteClient(profile.HubURL, 2*time.Second, effMode)
	token, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		debuglog.Logf("add", "auth failed node=%s err=%v", node.NodeID, err)
		fmt.Fprintf(stderr, "error: authenticate node: %v\n", err)
		return 1
	}

	proj := coteclient.Project{
		Key:    key,
		Title:  t,
		Goal:   strings.TrimSpace(*goal),
		Status: strings.TrimSpace(*status),
	}
	_, err = client.UpsertProject(token, proj)
	if errors.Is(err, coteclient.ErrUnauthorized) {
		client.InvalidateToken(node.NodeID)
		token, err = client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err == nil {
			_, err = client.UpsertProject(token, proj)
		}
	}
	if err != nil {
		debuglog.Logf("add", "upsert failed workspace=%s harness=%s err=%v", workspace, h, err)
		fmt.Fprintf(stderr, "error: upsert project: %v\n", err)
		return 1
	}
	debuglog.Logf("add", "ok project=%s workspace=%s harness=%s mode=%s", key, node.WorkspaceName, h, effMode)

	fmt.Fprintf(stdout, "✓ Project %q → workspace %s\n", t, node.WorkspaceName)
	if ruleStatus == rules.StatusAsk && !*noSaveRule {
		matchPattern := remote
		if matchPattern == "" {
			matchPattern = projectkey.ResolveDir(cwd)
		}
		if matchPattern != "" {
			if code := runRulesAdd([]string{"--match", matchPattern, "--workspace", node.WorkspaceName}, io.Discard, io.Discard); code == 0 {
				fmt.Fprintf(stdout, "✓ Saved workspace rule: %s → %s\n", matchPattern, node.WorkspaceName)
			}
		}
	}
	if ruleStatus == rules.StatusIgnore || isEmitDisabled() {
		fmt.Fprintln(stdout, "Note: local hooks are still ignored for this directory (remove the ignore rule in rules.yaml or .cote-disable to resume automatic updates).")
	}
	return 0
}

func enrolledWorkspaces(p *config.Profile, harness string) []string {
	seen := map[string]struct{}{}
	prefix := harness + "/"
	for k, ref := range p.Nodes {
		if strings.HasPrefix(k, prefix) && ref.WorkspaceName != "" {
			seen[ref.WorkspaceName] = struct{}{}
		}
	}
	if len(seen) == 0 {
		for _, ref := range p.Nodes {
			if ref.WorkspaceName != "" {
				seen[ref.WorkspaceName] = struct{}{}
			}
		}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}
