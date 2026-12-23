package cmd

import (
	"crypto/rand"
	"encoding/hex"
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

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/harness"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
	"agentcote/cli/internal/signing"
)

// CLIVersion is set by main() so `cote doctor` can perform optional 24h update checks.
var CLIVersion = "dev"

// DoctorCheck represents a single readiness check in `cote doctor`.
type DoctorCheck struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	OK       bool   `json:"ok"`
	Required bool   `json:"required"`
	Detail   string `json:"detail,omitempty"`
	Fix      string `json:"fix,omitempty"`
}

// DoctorReport is the structured output of `cote doctor --json`.
type DoctorReport struct {
	Ready                bool          `json:"ready"`
	Harness              string        `json:"harness"`
	Profile              string        `json:"profile,omitempty"`
	HubURL               string        `json:"hub_url,omitempty"`
	ModeCap              string        `json:"mode_cap,omitempty"`
	EffectiveMode        string        `json:"effective_mode,omitempty"`
	SigningKeyPinned     bool          `json:"signing_key_pinned"`
	OwnerKeyID           string        `json:"owner_key_id,omitempty"`
	RequireSignedControl bool          `json:"require_signed_control"`
	DebugMode            bool          `json:"debug_mode"`
	ProjectKey           string        `json:"project_key,omitempty"`
	Workspace            string        `json:"workspace,omitempty"`
	Checks               []DoctorCheck `json:"checks"`
}

// RunDoctor implements `cote doctor [--harness claude-code|antigravity|codex] [--profile P] [--smoke] [--apply-update] [--json]`.
func RunDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	profileFlag := fs.String("profile", "", "profile name")
	smokeFlag := fs.Bool("smoke", false, "run a self-cleaning live round-trip smoke test")
	applyUpdate := fs.Bool("apply-update", false, "install an available CLI update if one is detected")
	jsonOut := fs.Bool("json", false, "output machine-readable JSON")
	setUsage(fs,
		"cote doctor [--harness <name>] [--profile <name>] [--smoke] [--apply-update] [--json]",
		"Check local AgentCote configuration, server reachability, rules, node auth, harness skill, and optional live smoke test.",
		"  cote doctor --harness claude-code\n  cote doctor --smoke --json\n  cote doctor --apply-update",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	report := DoctorReport{
		DebugMode: debuglog.Enabled(),
		Checks:    make([]DoctorCheck, 0, 8),
	}
	debuglog.Logf("doctor", "start harness_flag=%q profile=%q smoke=%v apply_update=%v", *harnessFlag, *profileFlag, *smokeFlag, *applyUpdate)

	// Headless cloud/proxy fast-path: verify HubURL, /api/health, and /api/cote/me
	// without requiring config.json, rules.yaml, or macOS Keychain.
	if hl := ResolveHeadless(); hl.Active {
		report.Profile = "headless (" + hl.AuthMode + ")"
		report.HubURL = hl.HubURL
		report.ModeCap = hl.ModeCap
		report.EffectiveMode = hl.ModeCap
		report.Harness = strings.TrimSpace(*harnessFlag)
		if report.Harness == "" {
			report.Harness = "antigravity"
		}
		report.Workspace = hl.Workspace
		if cwd, err := os.Getwd(); err == nil {
			report.ProjectKey, _ = projectkey.Key(cwd)
		}
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "hub_configured",
			Label:    "Hub configured (headless)",
			OK:       true,
			Required: true,
			Detail:   fmt.Sprintf("%s (auth: %s)", hl.HubURL, hl.AuthMode),
		})
		hlClient := newCoteClient(hl.HubURL, 3*time.Second, hl.ModeCap)
		if err := hlClient.Health(); err != nil {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "hub_reachable",
				Label:    "Hub reachable",
				OK:       false,
				Required: true,
				Detail:   err.Error(),
				Fix:      "Verify COTE_HUB_URL and outbound network egress policy",
			})
		} else {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "hub_reachable",
				Label:    "Hub reachable",
				OK:       true,
				Required: true,
				Detail:   "GET /api/health 200",
			})
		}
		nodeID, wsID, err := hlClient.Me(hl.Token)
		if err != nil {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "node_auth",
				Label:    "Node authentication",
				OK:       false,
				Required: true,
				Detail:   err.Error(),
				Fix:      "Verify X-Cote-Node-Token (Network Secret) or COTE_NODE_TOKEN",
			})
		} else {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "node_auth",
				Label:    "Node authentication",
				OK:       true,
				Required: true,
				Detail:   fmt.Sprintf("verified node %s (workspace %s) via /api/cote/me", nodeID, wsID),
			})
		}
		ready := true
		for _, c := range report.Checks {
			if c.Required && !c.OK {
				ready = false
				break
			}
		}
		report.Ready = ready
		if *jsonOut {
			enc := json.NewEncoder(stdout)
			enc.SetIndent("", "  ")
			_ = enc.Encode(report)
		} else {
			fmt.Fprintf(stdout, "Mode: %s (headless: %s)\n", report.ModeCap, hl.AuthMode)
			if report.DebugMode {
				fmt.Fprintf(stdout, "Debug mode: enabled (%s)\n", debuglog.LogPath())
			}
			for _, c := range report.Checks {
				mark := "✓"
				if !c.OK {
					mark = "✗"
				}
				fmt.Fprintf(stdout, "%s %s: %s\n", mark, c.Label, c.Detail)
				if !c.OK && c.Fix != "" {
					fmt.Fprintf(stdout, "    Fix: %s\n", c.Fix)
				}
			}
			if report.Ready {
				fmt.Fprintln(stdout, "\nReady: all required checks passed.")
			} else {
				fmt.Fprintln(stdout, "\nNot ready: resolve the ✗ items above and re-run `cote doctor`.")
			}
		}
		if report.Ready {
			return 0
		}
		return 1
	}

	// 1. hub_configured
	var profile *config.Profile
	cfg, cfgErr := config.Load()
	if cfgErr != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "hub_configured",
			Label:    "Hub configured",
			OK:       false,
			Required: true,
			Detail:   cfgErr.Error(),
			Fix:      "cote login --url https://cote.example.com",
		})
	} else {
		pName := *profileFlag
		if pName == "" {
			pName = cfg.Default
		}
		p, err := cfg.Active(*profileFlag)
		if err != nil || strings.TrimSpace(p.HubURL) == "" {
			detail := "no hub profile configured"
			if err != nil {
				detail = err.Error()
			}
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "hub_configured",
				Label:    "Hub configured",
				OK:       false,
				Required: true,
				Detail:   detail,
				Fix:      "cote login --url https://cote.example.com",
			})
		} else {
			profile = p
			report.Profile = pName
			report.HubURL = p.HubURL
			report.ModeCap = p.ModeCap
			report.EffectiveMode = p.ModeCap
			report.DebugMode = config.IsDebugEnabled(cfg)
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "hub_configured",
				Label:    "Hub configured",
				OK:       true,
				Required: true,
				Detail:   p.HubURL,
			})
		}
	}

	h := resolveHarness(profile, *harnessFlag, "")
	report.Harness = h

	// 2. hub_reachable
	var client *coteclient.Client
	if profile == nil {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "hub_reachable",
			Label:    "Hub reachable",
			OK:       false,
			Required: true,
			Detail:   "skipped (hub not configured)",
			Fix:      "cote login --url https://cote.example.com",
		})
	} else {
		client = newCoteClient(profile.HubURL, 2*time.Second, profile.ModeCap)
		if err := client.Health(); err != nil {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "hub_reachable",
				Label:    "Hub reachable",
				OK:       false,
				Required: true,
				Detail:   err.Error(),
				Fix:      fmt.Sprintf("Verify the hub is running at %s", profile.HubURL),
			})
		} else {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "hub_reachable",
				Label:    "Hub reachable",
				OK:       true,
				Required: true,
				Detail:   "GET /api/health 200",
			})
			report.Checks = append(report.Checks, hubVersionCheck(client))
		}
	}

	// 3. rules_file
	rulesPath := filepath.Join(config.ConfigDir(), "rules.yaml")
	var ruleList []rules.Rule
	if _, statErr := os.Stat(rulesPath); statErr != nil {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "rules_file",
			Label:    "Workspace rules file",
			OK:       false,
			Required: true,
			Detail:   fmt.Sprintf("%s not found", rulesPath),
			Fix:      "cote rules init --workspace ask",
		})
	} else {
		loaded, err := rules.Load(rulesPath)
		if err != nil || len(loaded) == 0 {
			detail := "rules.yaml is empty"
			if err != nil {
				detail = err.Error()
			}
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "rules_file",
				Label:    "Workspace rules file",
				OK:       false,
				Required: true,
				Detail:   detail,
				Fix:      "cote rules init --workspace ask",
			})
		} else {
			ruleList = loaded
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "rules_file",
				Label:    "Workspace rules file",
				OK:       true,
				Required: true,
				Detail:   fmt.Sprintf("%d rule(s) in %s", len(loaded), rulesPath),
			})
		}
	}

	// 4. harness_enrolled
	var enrolledNodes []config.NodeRef
	if profile != nil {
		prefix := h + "/"
		keys := make([]string, 0, len(profile.Nodes))
		for k := range profile.Nodes {
			if strings.HasPrefix(k, prefix) {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			enrolledNodes = append(enrolledNodes, profile.Nodes[k])
		}
	}
	if len(enrolledNodes) == 0 {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "harness_enrolled",
			Label:    fmt.Sprintf("Harness %q enrolled", h),
			OK:       false,
			Required: true,
			Detail:   fmt.Sprintf("no enrolled nodes for harness %q", h),
			Fix:      fmt.Sprintf("cote enroll --harness %s", h),
		})
	} else {
		wsNames := make([]string, 0, len(enrolledNodes))
		for _, n := range enrolledNodes {
			wsNames = append(wsNames, n.WorkspaceName)
		}
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "harness_enrolled",
			Label:    fmt.Sprintf("Harness %q enrolled", h),
			OK:       true,
			Required: true,
			Detail:   strings.Join(wsNames, ", "),
		})
	}

	// 5. node_auth
	if client == nil || len(enrolledNodes) == 0 {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "node_auth",
			Label:    "Node authentication",
			OK:       false,
			Required: true,
			Detail:   "skipped (hub or enrolled node missing)",
			Fix:      fmt.Sprintf("cote enroll --harness %s", h),
		})
	} else {
		var authErr error
		verifiedCount := 0
		for _, n := range enrolledNodes {
			pw, err := secrets.Load(h + "/" + n.NodeID)
			if err != nil {
				authErr = fmt.Errorf("missing secret for %s (%s): %w", n.WorkspaceName, n.NodeID, err)
				break
			}
			tok, err := client.AuthNodeFor(n.NodeID, n.Identity, pw)
			if err != nil {
				authErr = fmt.Errorf("auth failed for %s (%s): %w", n.WorkspaceName, n.NodeID, err)
				break
			}
			_, _, err = client.Me(tok)
			if errors.Is(err, coteclient.ErrUnauthorized) {
				client.InvalidateToken(n.NodeID)
				tok, err = client.AuthNodeFor(n.NodeID, n.Identity, pw)
				if err == nil {
					_, _, err = client.Me(tok)
				}
			}
			if err != nil {
				authErr = fmt.Errorf("node %s (%s) rejected by hub: %w", n.WorkspaceName, n.NodeID, err)
				break
			}
			verifiedCount++
		}
		if authErr != nil {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "node_auth",
				Label:    "Node authentication",
				OK:       false,
				Required: true,
				Detail:   authErr.Error(),
				Fix:      fmt.Sprintf("cote enroll --harness %s", h),
			})
		} else {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "node_auth",
				Label:    "Node authentication",
				OK:       true,
				Required: true,
				Detail:   fmt.Sprintf("%d/%d node(s) verified via /api/cote/me", verifiedCount, len(enrolledNodes)),
			})
		}
	}

	// 6. harness_skill (recommended, non-required)
	if harness.IsInstalled(h) {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "harness_skill",
			Label:    fmt.Sprintf("Harness %q skill installed", h),
			OK:       true,
			Required: false,
			Detail:   "installed",
		})
	} else {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "harness_skill",
			Label:    fmt.Sprintf("Harness %q skill installed", h),
			OK:       false,
			Required: false,
			Detail:   "project-ops skill not found",
			Fix:      fmt.Sprintf("cote setup-harness --harness %s", h),
		})
	}

	// 7. project_workspace (informational)
	if cwd, err := os.Getwd(); err == nil {
		effDir, relAnchor, anchored := projectkey.AnchorTarget(cwd)
		key, _ := projectkey.Key(cwd)
		remote := projectkey.Remote(cwd)
		report.ProjectKey = key
		ws, status, ruleMode := rules.ResolveMatch(ruleList, effDir, remote)
		effMode := rules.EffectiveMode(ruleMode, report.ModeCap)
		report.EffectiveMode = effMode
		if client != nil {
			client.SetTelemetry(effMode, CLIVersion)
		}
		anchorSuffix := ""
		if anchored {
			anchorSuffix = fmt.Sprintf(" (via %s -> %s)", projectkey.AnchorFile, relAnchor)
		}
		if isEmitDisabled() {
			report.Workspace = "ignore"
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "project_workspace",
				Label:    "Current directory workspace",
				OK:       true,
				Required: false,
				Detail:   fmt.Sprintf("%s -> ignored (.cote-disable or COTE_DISABLED=1)%s", key, anchorSuffix),
			})
		} else if status == rules.StatusIgnore {
			report.Workspace = "ignore"
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "project_workspace",
				Label:    "Current directory workspace",
				OK:       true,
				Required: false,
				Detail:   fmt.Sprintf("%s -> ignored (rules.yaml)%s", key, anchorSuffix),
			})
		} else if status == rules.StatusMatched {
			report.Workspace = ws
			detail := fmt.Sprintf("%s -> %s%s", key, ws, anchorSuffix)
			if ruleMode != "" {
				detail += fmt.Sprintf(" (mode override: %s)", ruleMode)
			}
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "project_workspace",
				Label:    "Current directory workspace",
				OK:       true,
				Required: false,
				Detail:   detail,
			})
		} else {
			report.Workspace = "ask"
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "project_workspace",
				Label:    "Current directory workspace",
				OK:       false,
				Required: false,
				Detail:   fmt.Sprintf("%s -> ask (no rule matched)%s", key, anchorSuffix),
				Fix:      "Run `cote add` inside a repo, `cote link <subdir>` in a parent workspace folder, or `cote rules add --match \"*\" --workspace Personal`",
			})
		}
	}

	// 8. recent_hook_errors (informational)
	if errCount, lastErr := recentEmitErrors(24 * time.Hour); errCount > 0 {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "recent_hook_errors",
			Label:    "Recent hook errors (24h)",
			OK:       false,
			Required: false,
			Detail:   fmt.Sprintf("%d hook error(s) (latest: %s)", errCount, lastErr),
			Fix:      "If the hub was unreachable, nothing: each session's newest event is sent later. If a folder isn't enrolled: `cote add` inside the repo, `cote link <subdir>` in a parent workspace folder, or `cote rules add`",
		})
	} else {
		report.Checks = append(report.Checks, DoctorCheck{
			ID:       "recent_hook_errors",
			Label:    "Recent hook errors (24h)",
			OK:       true,
			Required: false,
			Detail:   "none",
		})
	}

	// 7b. optional control signing status
	if profile != nil {
		report.SigningKeyPinned = strings.TrimSpace(profile.OwnerPubKey) != ""
		report.OwnerKeyID = strings.TrimSpace(profile.OwnerKeyID)
		report.RequireSignedControl = profile.RequireSignedControl
		if report.SigningKeyPinned {
			sigDetail := fmt.Sprintf("pinned %s (%s)", signing.FormatKeyID(report.OwnerKeyID), profile.SigningPolicy())
			sigOK := true
			sigFix := ""
			if client != nil && len(enrolledNodes) > 0 {
				if pw, err := secrets.Load(h + "/" + enrolledNodes[0].NodeID); err == nil && pw != "" {
					if tok, err := client.AuthNodeFor(enrolledNodes[0].NodeID, enrolledNodes[0].Identity, pw); err == nil && tok != "" {
						if skInfo, err := client.GetSigningKey(tok); err == nil && skInfo.Enabled && skInfo.KeyID != "" && !strings.EqualFold(skInfo.KeyID, report.OwnerKeyID) {
							sigOK = false
							sigDetail = fmt.Sprintf("hub rotated signing key (%s != pinned %s)", signing.FormatKeyID(skInfo.KeyID), signing.FormatKeyID(report.OwnerKeyID))
							sigFix = "cote trust"
						}
					}
				}
			}
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "control_signing",
				Label:    "Control message signing",
				OK:       sigOK,
				Required: false,
				Detail:   sigDetail,
				Fix:      sigFix,
			})
		}
	}

	// 8. optional live self-cleaning smoke test (--smoke)
	if *smokeFlag {
		smokeChk := runDoctorSmoke(client, profile, h, report.ProjectKey, report.Workspace, report.EffectiveMode)
		report.Checks = append(report.Checks, smokeChk)
	}

	// 9. 24h cached CLI update check (non-blocking, never auto-downloads unless --apply-update is passed)
	if latest := CheckForUpdateCached(CLIVersion, report.HubURL); latest != "" {
		if *applyUpdate {
			debuglog.Logf("doctor", "applying update %s -> %s via --apply-update", CLIVersion, latest)
			var uOut, uErr strings.Builder
			uCode := RunUpdate([]string{"--version", latest, "--yes"}, CLIVersion, &uOut, &uErr)
			if !*jsonOut && uOut.Len() > 0 {
				_, _ = io.WriteString(stdout, uOut.String())
			}
			if uCode == 0 {
				report.Checks = append(report.Checks, DoctorCheck{
					ID:       "cli_update",
					Label:    "CLI update applied",
					OK:       true,
					Required: false,
					Detail:   fmt.Sprintf("%s -> %s", CLIVersion, latest),
				})
			} else {
				report.Checks = append(report.Checks, DoctorCheck{
					ID:       "cli_update",
					Label:    "CLI update",
					OK:       false,
					Required: false,
					Detail:   strings.TrimSpace(uErr.String()),
					Fix:      "cote update",
				})
			}
		} else if cfg != nil && cfg.AutoUpdate {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "cli_update",
				Label:    "CLI update available (auto-update enabled)",
				OK:       false,
				Required: false,
				Detail:   fmt.Sprintf("%s -> %s", CLIVersion, latest),
				Fix:      "cote doctor --apply-update (or cote update)",
			})
		} else {
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "cli_update",
				Label:    "CLI update available",
				OK:       false,
				Required: false,
				Detail:   fmt.Sprintf("%s -> %s", CLIVersion, latest),
				Fix:      "cote update",
			})
		}
	}

	ready := true
	for _, c := range report.Checks {
		if c.Required && !c.OK {
			ready = false
			break
		}
	}
	report.Ready = ready
	debuglog.Logf("doctor", "done ready=%v harness=%s mode=%s effective_mode=%s workspace=%s", report.Ready, report.Harness, report.ModeCap, report.EffectiveMode, report.Workspace)

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
		if report.ModeCap != "" {
			if report.EffectiveMode != "" && report.EffectiveMode != report.ModeCap {
				fmt.Fprintf(stdout, "Mode: %s (effective: %s via rules.yaml, harness: %s)\n", report.ModeCap, report.EffectiveMode, report.Harness)
			} else {
				fmt.Fprintf(stdout, "Mode: %s (harness: %s)\n", report.ModeCap, report.Harness)
			}
		}
		if report.DebugMode {
			fmt.Fprintf(stdout, "Debug mode: enabled (%s)\n", debuglog.LogPath())
		}
		for _, c := range report.Checks {
			mark := "✓"
			if !c.OK {
				if c.Required {
					mark = "✗"
				} else {
					mark = "○"
				}
			}
			if c.Detail != "" {
				fmt.Fprintf(stdout, "%s %s: %s\n", mark, c.Label, c.Detail)
			} else {
				fmt.Fprintf(stdout, "%s %s\n", mark, c.Label)
			}
			if !c.OK && c.Fix != "" {
				fmt.Fprintf(stdout, "    Fix: %s\n", c.Fix)
			}
		}
		if report.Ready {
			fmt.Fprintln(stdout, "\nReady: all required checks passed.")
		} else {
			fmt.Fprintln(stdout, "\nNot ready: resolve the ✗ items above and re-run `cote doctor`.")
		}
	}

	if report.Ready {
		return 0
	}
	return 1
}

func runDoctorSmoke(client *coteclient.Client, profile *config.Profile, harnessName, projKey, workspace, effectiveMode string) DoctorCheck {
	chk := DoctorCheck{
		ID:       "smoke_test",
		Label:    "Live smoke test",
		OK:       false,
		Required: true,
	}
	if client == nil || profile == nil || projKey == "" || workspace == "" || strings.EqualFold(workspace, "ask") {
		chk.Detail = "skipped (hub, workspace, or project not ready)"
		chk.Fix = "Resolve required checks and ensure current directory matches a workspace rule"
		return chk
	}
	node, ok := profile.FindNode(harnessName, workspace)
	if !ok {
		chk.Detail = fmt.Sprintf("not enrolled for workspace %q (harness %q)", workspace, harnessName)
		chk.Fix = fmt.Sprintf("cote enroll --harness %s", harnessName)
		return chk
	}
	pw, err := secrets.Load(harnessName + "/" + node.NodeID)
	if err != nil {
		chk.Detail = fmt.Sprintf("load secret: %v", err)
		chk.Fix = fmt.Sprintf("cote enroll --harness %s", harnessName)
		return chk
	}
	tok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		chk.Detail = fmt.Sprintf("auth: %v", err)
		return chk
	}

	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	smokeID := "smoke-" + hex.EncodeToString(rnd[:])

	emitEvent := func(evType string, payload map[string]any) error {
		return client.Event(tok, coteclient.Event{
			HarnessSessionID: smokeID,
			ProjectKey:       projKey,
			Type:             evType,
			Payload:          payload,
		})
	}

	if err := emitEvent("session.start", nil); err != nil {
		chk.Detail = fmt.Sprintf("session.start failed: %v", err)
		return chk
	}
	if err := emitEvent("status", map[string]any{"text": "AgentCote smoke test"}); err != nil {
		_ = emitEvent("session.end", nil)
		chk.Detail = fmt.Sprintf("status failed: %v", err)
		return chk
	}
	if err := emitEvent("turn.end", nil); err != nil {
		_ = emitEvent("session.end", nil)
		chk.Detail = fmt.Sprintf("turn.end failed: %v", err)
		return chk
	}
	if effectiveMode == config.ModeControl {
		if _, err := client.Lease(tok, smokeID, projKey, 1); err != nil {
			_ = emitEvent("session.end", nil)
			chk.Detail = fmt.Sprintf("control lease failed: %v", err)
			return chk
		}
	}
	if err := emitEvent("session.end", nil); err != nil {
		chk.Detail = fmt.Sprintf("session.end failed: %v", err)
		return chk
	}

	chk.OK = true
	if effectiveMode == config.ModeControl {
		chk.Detail = fmt.Sprintf("session %s verified (events + control lease + cleanup)", smokeID)
	} else {
		chk.Detail = fmt.Sprintf("session %s verified (events + cleanup)", smokeID)
	}
	return chk
}

func recentEmitErrors(maxAge time.Duration) (int, string) {
	logPath := filepath.Join(config.StateDir(), "emit-errors.log")
	data, err := os.ReadFile(logPath)
	if err != nil {
		return 0, ""
	}
	cutoff := time.Now().Add(-maxAge)
	count := 0
	latest := ""
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		sp := strings.IndexByte(line, ' ')
		if sp <= 0 {
			continue
		}
		ts, err := time.Parse(time.RFC3339, line[:sp])
		if err != nil || ts.Before(cutoff) {
			continue
		}
		count++
		msg := strings.TrimSpace(line[sp+1:])
		if len(msg) > 160 {
			msg = msg[:157] + "..."
		}
		latest = msg
	}
	return count, latest
}

// MinHubVersion is the oldest hub release this CLI's commands work against.
const MinHubVersion = "1.1.0"

// hubVersionCheck compares the hub's release with MinHubVersion. An older hub keeps working for
// the commands it has; the rest fail with coteclient.ErrHubMissingRoute until the hub is upgraded.
func hubVersionCheck(client *coteclient.Client) DoctorCheck {
	c := DoctorCheck{ID: "hub_version", Label: "Hub version", OK: true}
	hub, err := client.HubVersion()
	if err != nil {
		c.Detail = fmt.Sprintf("unknown (%v)", err)
		return c
	}
	if _, ok := parseSemver(hub); !ok {
		c.Detail = fmt.Sprintf("%s (development build, not compared)", hub)
		return c
	}
	if isNewerVersion(hub, MinHubVersion) {
		c.OK = false
		c.Detail = fmt.Sprintf("hub %s is older than this CLI needs (%s or newer); newer commands will fail", hub, MinHubVersion)
		c.Fix = fmt.Sprintf("Upgrade the hub deployment to %s or newer, or install a CLI that matches the hub", MinHubVersion)
		return c
	}
	c.Detail = fmt.Sprintf("hub %s, CLI %s", hub, CLIVersion)
	return c
}
