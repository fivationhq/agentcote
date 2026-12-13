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

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/harness"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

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
	Ready      bool          `json:"ready"`
	Harness    string        `json:"harness"`
	Profile    string        `json:"profile,omitempty"`
	HubURL     string        `json:"hub_url,omitempty"`
	ProjectKey string        `json:"project_key,omitempty"`
	Workspace  string        `json:"workspace,omitempty"`
	Checks     []DoctorCheck `json:"checks"`
}

// RunDoctor implements `cote doctor [--harness claude-code|antigravity|codex] [--profile P] [--json]`.
func RunDoctor(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	harnessFlag := fs.String("harness", "claude-code", "harness name (claude-code, antigravity, codex)")
	profileFlag := fs.String("profile", "", "profile name")
	jsonOut := fs.Bool("json", false, "output machine-readable JSON")
	setUsage(fs,
		"cote doctor [--harness <name>] [--profile <name>] [--json]",
		"Check local AgentCote configuration, server reachability, rules, node auth, and harness skill.",
		"  cote doctor --harness claude-code\n  cote doctor --harness antigravity --json",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	h := strings.TrimSpace(*harnessFlag)
	if h == "" {
		h = "claude-code"
	}

	report := DoctorReport{
		Harness: h,
		Checks:  make([]DoctorCheck, 0, 7),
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
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "hub_configured",
				Label:    "Hub configured",
				OK:       true,
				Required: true,
				Detail:   p.HubURL,
			})
		}
	}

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
		client = coteclient.New(profile.HubURL, 2*time.Second)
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
		key, _ := projectkey.Key(cwd)
		remote := projectkey.Remote(cwd)
		report.ProjectKey = key
		ws, ok := rules.Resolve(ruleList, cwd, remote)
		if ok {
			report.Workspace = ws
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "project_workspace",
				Label:    "Current directory workspace",
				OK:       true,
				Required: false,
				Detail:   fmt.Sprintf("%s -> %s", key, ws),
			})
		} else {
			report.Workspace = "ask"
			report.Checks = append(report.Checks, DoctorCheck{
				ID:       "project_workspace",
				Label:    "Current directory workspace",
				OK:       false,
				Required: false,
				Detail:   fmt.Sprintf("%s -> ask (no rule matched)", key),
				Fix:      "cote rules add --match \"*\" --workspace Personal",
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

	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(report)
	} else {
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
