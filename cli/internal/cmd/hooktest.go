package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"agentcote/cli/internal/antigravity"
	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/harness"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/secrets"
)

// HookTestCheck represents a single check in `cote hook-test`.
type HookTestCheck struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// HookTestReport is the structured output of `cote hook-test --json`.
type HookTestReport struct {
	OK            bool            `json:"ok"`
	Harness       string          `json:"harness"`
	TwoWay        bool            `json:"two_way"`
	LocalMode     string          `json:"local_mode"`
	EffectiveMode string          `json:"effective_mode"`
	LatencyMS     int64           `json:"latency_ms,omitempty"`
	Checks        []HookTestCheck `json:"checks"`
	NextSteps     []string        `json:"next_steps,omitempty"`
}

// RunHookTest implements `cote hook-test [--harness claude-code|antigravity|codex] [--two-way] [--profile <name>] [--json]`.
func RunHookTest(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("hook-test", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessFlag := fs.String("harness", "", "harness to validate (claude-code, antigravity, codex)")
	twoWay := fs.Bool("two-way", false, "verify two-way control/inbox delivery readiness")
	profileFlag := fs.String("profile", "", "profile name")
	jsonOut := fs.Bool("json", false, "output machine-readable JSON")
	setUsage(fs,
		"cote hook-test [--harness <claude-code|antigravity|codex>] [--two-way] [--profile <name>] [--json]",
		"Validate installed hook configs, effective mode, live hub /api/cote/me reachability + latency, and optional two-way control readiness.",
		"  cote hook-test\n  cote hook-test --harness claude-code --two-way\n  cote hook-test --harness antigravity --two-way --json",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	hl := ResolveHeadless()
	var profile *config.Profile
	if !hl.Active {
		if cfg, err := config.Load(); err == nil {
			if p, err := cfg.Active(*profileFlag); err == nil {
				profile = p
			}
		}
	}

	h := strings.ToLower(strings.TrimSpace(resolveHarness(profile, *harnessFlag, "")))
	if h != "claude-code" && h != "antigravity" && h != "codex" {
		fmt.Fprintf(stderr, "error: unsupported harness %q (expected claude-code, antigravity, or codex)\n", h)
		return 2
	}

	localMode := config.ModeMonitor
	if hl.Active {
		localMode = hl.ModeCap
	} else if profile != nil {
		localMode = profile.ModeCap
	}
	cwd, _ := os.Getwd()
	effMode, ruleMode := effectiveModeForDir(cwd, localMode)

	report := HookTestReport{
		Harness:       h,
		TwoWay:        *twoWay,
		LocalMode:     localMode,
		EffectiveMode: effMode,
		Checks:        make([]HookTestCheck, 0, 5),
	}

	// 1. Hook configuration check
	hookChk, hookTwoWayReady := checkHarnessHookConfig(h)
	report.Checks = append(report.Checks, hookChk)

	// 2. Mode check
	modeDetail := fmt.Sprintf("profile=%s, effective=%s", localMode, effMode)
	if ruleMode != "" {
		modeDetail += fmt.Sprintf(" (overridden by rules.yaml: %s)", ruleMode)
	}
	modeOK := true
	modeFix := ""
	if *twoWay && effMode != config.ModeControl {
		modeOK = false
		if ruleMode == config.ModeMonitor {
			modeFix = "Remove the monitor mode override in rules.yaml or add `--mode control` for this repo"
		} else {
			modeFix = "cote mode set control"
		}
	}
	report.Checks = append(report.Checks, HookTestCheck{
		ID:     "mode",
		Label:  "Effective mode",
		OK:     modeOK,
		Detail: modeDetail,
		Fix:    modeFix,
	})

	// 3. Live hub /api/cote/me reachability + latency
	meChk, latencyMS, authClient, authTok := checkHubMeReachability(hl, profile, h, effMode)
	report.LatencyMS = latencyMS
	report.Checks = append(report.Checks, meChk)

	// 4. Optional --two-way readiness verification
	if *twoWay {
		twoWayChk := checkTwoWayReadiness(h, effMode, hookTwoWayReady, authClient, authTok, cwd)
		report.Checks = append(report.Checks, twoWayChk)
	}

	allOK := true
	for _, c := range report.Checks {
		if !c.OK {
			allOK = false
			if c.Fix != "" {
				report.NextSteps = append(report.NextSteps, c.Fix)
			}
		}
	}
	report.OK = allOK

	if errCount, lastErr := recentEmitErrors(24 * time.Hour); errCount > 0 {
		report.NextSteps = append(report.NextSteps,
			fmt.Sprintf("Note: %d hook error(s) in the last 24h (latest: %s). If a folder isn't enrolled, run `cote link <subdir>` in parent workspaces or `cote rules add`.", errCount, lastErr),
		)
	}

	if allOK && *twoWay {
		report.NextSteps = append(report.NextSteps,
			"Send a test instruction from the AgentCote dashboard or run `cote steer --session <id> --text \"ping\"` and verify delivery via `cote inbox`.",
		)
	}

	debuglog.Logf("hook-test", "harness=%s two_way=%v ok=%v mode=%s latency_ms=%d", h, *twoWay, report.OK, effMode, report.LatencyMS)

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		fmt.Fprintf(stdout, "Hook Test (%s, effective mode: %s)\n", report.Harness, report.EffectiveMode)
		for _, c := range report.Checks {
			mark := "✓"
			if !c.OK {
				mark = "✗"
			}
			if c.Detail != "" {
				fmt.Fprintf(stdout, "  %s %s: %s\n", mark, c.Label, c.Detail)
			} else {
				fmt.Fprintf(stdout, "  %s %s\n", mark, c.Label)
			}
			if !c.OK && c.Fix != "" {
				fmt.Fprintf(stdout, "      Fix: %s\n", c.Fix)
			}
		}
		if len(report.NextSteps) > 0 {
			fmt.Fprintln(stdout, "\nNext steps:")
			for _, step := range report.NextSteps {
				fmt.Fprintf(stdout, "  - %s\n", step)
			}
		}
	}

	if report.OK {
		return 0
	}
	return 1
}

func claudePluginHooksPath() string {
	dir := strings.TrimSpace(os.Getenv("COTE_CLAUDE_PLUGIN_DIR"))
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("HUB_CLAUDE_PLUGIN_DIR"))
	}
	if dir == "" {
		dir = filepath.Join(config.ConfigDir(), "claude-plugin")
	}
	return filepath.Join(dir, "hooks", "hooks.json")
}

func checkHarnessHookConfig(h string) (HookTestCheck, bool) {
	switch h {
	case "claude-code":
		hooksPath := claudePluginHooksPath()
		data, err := os.ReadFile(hooksPath)
		if err != nil {
			return HookTestCheck{
				ID:     "hook_config",
				Label:  "Claude Code hooks.json",
				OK:     false,
				Detail: fmt.Sprintf("%s not found", hooksPath),
				Fix:    "cote setup-harness --harness claude-code",
			}, false
		}
		var parsed map[string]any
		if err := json.Unmarshal(data, &parsed); err != nil {
			return HookTestCheck{
				ID:     "hook_config",
				Label:  "Claude Code hooks.json",
				OK:     false,
				Detail: fmt.Sprintf("invalid JSON in %s: %v", hooksPath, err),
				Fix:    "cote update --refresh-hooks",
			}, false
		}
		hasAsyncRewake := strings.Contains(string(data), `"asyncRewake"`) && strings.Contains(string(data), "true")
		if !hasAsyncRewake {
			return HookTestCheck{
				ID:     "hook_config",
				Label:  "Claude Code hooks.json",
				OK:     false,
				Detail: fmt.Sprintf("%s is missing asyncRewake: true", hooksPath),
				Fix:    "cote update --refresh-hooks",
			}, false
		}
		detail := fmt.Sprintf("valid %s (asyncRewake: true)", hooksPath)
		if harness.IsInstalled("claude-code") {
			detail += ", plugin registered"
		}
		return HookTestCheck{
			ID:     "hook_config",
			Label:  "Claude Code hooks.json",
			OK:     true,
			Detail: detail,
		}, true

	case "antigravity":
		hooksPath := antigravity.HooksPath()
		data, err := os.ReadFile(hooksPath)
		if err != nil {
			return HookTestCheck{
				ID:     "hook_config",
				Label:  "Antigravity hooks.json",
				OK:     false,
				Detail: fmt.Sprintf("%s not found", hooksPath),
				Fix:    "cote setup-harness --harness antigravity",
			}, false
		}
		var parsed map[string]any
		if err := json.Unmarshal(data, &parsed); err != nil {
			return HookTestCheck{
				ID:     "hook_config",
				Label:  "Antigravity hooks.json",
				OK:     false,
				Detail: fmt.Sprintf("invalid JSON in %s: %v", hooksPath, err),
				Fix:    "cote setup-harness --harness antigravity",
			}, false
		}
		rawEntry, exists := parsed["agentcote"]
		if !exists {
			return HookTestCheck{
				ID:     "hook_config",
				Label:  "Antigravity hooks.json",
				OK:     false,
				Detail: fmt.Sprintf("%s does not contain an agentcote entry", hooksPath),
				Fix:    "cote setup-harness --harness antigravity",
			}, false
		}
		if entry, ok := rawEntry.(map[string]any); ok {
			if enabled, has := entry["enabled"].(bool); has && !enabled {
				return HookTestCheck{
					ID:     "hook_config",
					Label:  "Antigravity hooks.json",
					OK:     false,
					Detail: fmt.Sprintf("agentcote hook entry in %s is disabled", hooksPath),
					Fix:    "cote setup-harness --harness antigravity",
				}, false
			}
		}
		hasInboxHook := strings.Contains(string(data), "cote inbox --harness antigravity --from-stop-hook")
		detail := fmt.Sprintf("valid %s (agentcote enabled)", hooksPath)
		if hasInboxHook {
			detail += ", Stop inbox hook present"
		}
		return HookTestCheck{
			ID:     "hook_config",
			Label:  "Antigravity hooks.json",
			OK:     true,
			Detail: detail,
		}, hasInboxHook

	default: // codex
		if harness.IsInstalled("codex") {
			return HookTestCheck{
				ID:     "hook_config",
				Label:  "Codex skill",
				OK:     true,
				Detail: "project-ops skill installed",
			}, true
		}
		return HookTestCheck{
			ID:     "hook_config",
			Label:  "Codex skill",
			OK:     false,
			Detail: "project-ops skill not found",
			Fix:    "cote setup-harness --harness codex",
		}, false
	}
}

func checkHubMeReachability(hl HeadlessEnv, profile *config.Profile, h, effMode string) (HookTestCheck, int64, *coteclient.Client, string) {
	if hl.Active {
		client := newCoteClient(hl.HubURL, 3*time.Second, effMode)
		t0 := time.Now()
		nodeID, wsID, err := client.Me(hl.Token)
		latency := time.Since(t0).Milliseconds()
		if err != nil {
			return HookTestCheck{
				ID:     "hub_me",
				Label:  "Hub /api/cote/me reachability",
				OK:     false,
				Detail: err.Error(),
				Fix:    "Verify COTE_HUB_URL and COTE_NODE_TOKEN / proxy auth",
			}, latency, nil, ""
		}
		return HookTestCheck{
			ID:     "hub_me",
			Label:  "Hub /api/cote/me reachability",
			OK:     true,
			Detail: fmt.Sprintf("node %s (workspace %s) in %dms", nodeID, wsID, latency),
		}, latency, client, hl.Token
	}

	if profile == nil || strings.TrimSpace(profile.HubURL) == "" {
		return HookTestCheck{
			ID:     "hub_me",
			Label:  "Hub /api/cote/me reachability",
			OK:     false,
			Detail: "no hub profile configured",
			Fix:    "cote login --url https://cote.example.com",
		}, 0, nil, ""
	}

	// Pick an enrolled node for harness h (or any harness fallback).
	var chosen config.NodeRef
	chosenHarness := h
	found := false
	keys := make([]string, 0, len(profile.Nodes))
	for k := range profile.Nodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if strings.HasPrefix(k, h+"/") {
			chosen = profile.Nodes[k]
			found = true
			break
		}
	}
	if !found {
		return HookTestCheck{
			ID:     "hub_me",
			Label:  "Hub /api/cote/me reachability",
			OK:     false,
			Detail: fmt.Sprintf("no enrolled node for harness %q", h),
			Fix:    fmt.Sprintf("cote enroll --harness %s", h),
		}, 0, nil, ""
	}

	pw, err := secrets.Load(chosenHarness + "/" + chosen.NodeID)
	if err != nil {
		return HookTestCheck{
			ID:     "hub_me",
			Label:  "Hub /api/cote/me reachability",
			OK:     false,
			Detail: fmt.Sprintf("load secret: %v", err),
			Fix:    fmt.Sprintf("cote enroll --harness %s", h),
		}, 0, nil, ""
	}

	client := newCoteClient(profile.HubURL, 3*time.Second, effMode)
	tok, err := client.AuthNodeFor(chosen.NodeID, chosen.Identity, pw)
	if err != nil {
		return HookTestCheck{
			ID:     "hub_me",
			Label:  "Hub /api/cote/me reachability",
			OK:     false,
			Detail: fmt.Sprintf("auth failed: %v", err),
			Fix:    fmt.Sprintf("cote enroll --harness %s", h),
		}, 0, nil, ""
	}

	t0 := time.Now()
	nodeID, wsID, err := client.Me(tok)
	if errors.Is(err, coteclient.ErrUnauthorized) {
		client.InvalidateToken(chosen.NodeID)
		tok, err = client.AuthNodeFor(chosen.NodeID, chosen.Identity, pw)
		if err == nil {
			t0 = time.Now()
			nodeID, wsID, err = client.Me(tok)
		}
	}
	latency := time.Since(t0).Milliseconds()
	if err != nil {
		return HookTestCheck{
			ID:     "hub_me",
			Label:  "Hub /api/cote/me reachability",
			OK:     false,
			Detail: err.Error(),
			Fix:    fmt.Sprintf("Verify hub at %s and node enrollment", profile.HubURL),
		}, latency, nil, ""
	}
	return HookTestCheck{
		ID:     "hub_me",
		Label:  "Hub /api/cote/me reachability",
		OK:     true,
		Detail: fmt.Sprintf("node %s (workspace %s) in %dms", nodeID, wsID, latency),
	}, latency, client, tok
}

func checkTwoWayReadiness(h, effMode string, hookTwoWayReady bool, client *coteclient.Client, token, cwd string) HookTestCheck {
	if effMode != config.ModeControl {
		return HookTestCheck{
			ID:     "two_way",
			Label:  "Two-way inbox / control readiness",
			OK:     false,
			Detail: fmt.Sprintf("effective mode is %q; control mode is required for two-way inbox delivery", effMode),
			Fix:    "cote mode set control",
		}
	}
	if !hookTwoWayReady {
		return HookTestCheck{
			ID:     "two_way",
			Label:  "Two-way inbox / control readiness",
			OK:     false,
			Detail: fmt.Sprintf("hook config for %s is missing two-way delivery wiring", h),
			Fix:    "cote update --refresh-hooks",
		}
	}
	if client == nil || token == "" {
		return HookTestCheck{
			ID:     "two_way",
			Label:  "Two-way inbox / control readiness",
			OK:     false,
			Detail: "cannot verify /api/cote/lease because hub auth failed",
			Fix:    fmt.Sprintf("cote enroll --harness %s", h),
		}
	}

	// Verify /api/cote/lease endpoint is reachable in control mode using a harmless probe session ID.
	projKey := "hook-test"
	if cwd != "" {
		if k, err := projectkey.Key(cwd); err == nil && k != "" {
			projKey = k
		}
	}
	if _, err := client.Lease(token, "hook-test-probe", projKey, 1); err != nil {
		return HookTestCheck{
			ID:     "two_way",
			Label:  "Two-way inbox / control readiness",
			OK:     false,
			Detail: fmt.Sprintf("inbox lease probe failed: %v", err),
			Fix:    "Verify hub control endpoints (/api/cote/lease) and node permissions",
		}
	}
	return HookTestCheck{
		ID:     "two_way",
		Label:  "Two-way inbox / control readiness",
		OK:     true,
		Detail: "control mode active, hook wiring verified, and /api/cote/lease reachable",
	}
}
