package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/harness"
	"agentcote/cli/internal/secrets"
)

func findCheck(checks []DoctorCheck, id string) (DoctorCheck, bool) {
	for _, c := range checks {
		if c.ID == id {
			return c, true
		}
	}
	return DoctorCheck{}, false
}

func TestDoctorReportsMissingAndReady(t *testing.T) {
	// Subcase A: completely unconfigured environment.
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	var stdout, stderr bytes.Buffer
	code := RunDoctor([]string{"--harness", "antigravity", "--json"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("unconfigured doctor: expected exit 1, got %d (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}

	var report DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal doctor JSON: %v (raw=%q)", err, stdout.String())
	}
	if report.Ready {
		t.Fatal("expected report.Ready == false when unconfigured")
	}
	for _, id := range []string{"hub_configured", "rules_file", "harness_enrolled"} {
		chk, ok := findCheck(report.Checks, id)
		if !ok {
			t.Fatalf("missing check %q in report", id)
		}
		if chk.OK {
			t.Fatalf("expected check %q to be ok=false", id)
		}
		if chk.Fix == "" {
			t.Fatalf("expected non-empty fix for check %q", id)
		}
	}

	// Subcase B: fully configured environment with healthy hub.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"code":200,"message":"API is healthy."}`))
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-agy"),
				"record": map[string]any{"id": "node-agy"},
			})
		case "/api/cote/me":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"node_id":   "node-agy",
				"workspace": "ws-personal",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {
				HubURL:  srv.URL,
				ModeCap: config.ModeMonitor,
				Nodes: map[string]config.NodeRef{
					"antigravity/ws-personal": {
						NodeID:        "node-agy",
						Identity:      "node-agy@nodes.local",
						WorkspaceID:   "ws-personal",
						WorkspaceName: "Personal",
					},
				},
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if err := secrets.Store("antigravity/node-agy", "demo-pw"); err != nil {
		t.Fatalf("store secret: %v", err)
	}
	if err := os.WriteFile(filepath.Join(config.ConfigDir(), "rules.yaml"), []byte("- match: \"*\"\n  workspace: Personal\n"), 0600); err != nil {
		t.Fatalf("write rules: %v", err)
	}
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	if err := harness.Install("antigravity"); err != nil {
		t.Fatalf("harness.Install: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	code = RunDoctor([]string{"--harness", "antigravity", "--json"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("ready doctor: expected exit 0, got %d (stdout=%q stderr=%q)", code, stdout.String(), stderr.String())
	}
	var readyReport DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &readyReport); err != nil {
		t.Fatalf("unmarshal ready JSON: %v", err)
	}
	if !readyReport.Ready {
		t.Fatalf("expected readyReport.Ready == true, got %+v", readyReport)
	}
	for _, id := range []string{"hub_configured", "hub_reachable", "rules_file", "harness_enrolled", "node_auth", "harness_skill"} {
		chk, ok := findCheck(readyReport.Checks, id)
		if !ok || !chk.OK {
			t.Fatalf("expected check %q ok=true, got %+v (present=%v)", id, chk, ok)
		}
	}
}

func TestDoctorDetectsRevokedNode(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SKILLS_DIR", filepath.Join(tmp, "skills"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token":  makeCmdTestJWT("node-revoked"),
				"record": map[string]any{"id": "node-revoked"},
			})
		case "/api/cote/me":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"revoked"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cfg := &config.Config{
		Default: "prod",
		Profiles: map[string]config.Profile{
			"prod": {
				HubURL:  srv.URL,
				ModeCap: config.ModeMonitor,
				Nodes: map[string]config.NodeRef{
					"antigravity/ws-acme": {
						NodeID:        "node-revoked",
						Identity:      "node-revoked@nodes.local",
						WorkspaceID:   "ws-acme",
						WorkspaceName: "Acme",
					},
				},
			},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}
	if err := secrets.Store("antigravity/node-revoked", "demo-pw"); err != nil {
		t.Fatalf("store secret: %v", err)
	}
	if err := os.WriteFile(filepath.Join(config.ConfigDir(), "rules.yaml"), []byte("- match: \"*\"\n  workspace: Acme\n"), 0600); err != nil {
		t.Fatalf("write rules: %v", err)
	}

	var stdout, stderr bytes.Buffer
	code := RunDoctor([]string{"--harness", "antigravity", "--json"}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("revoked node doctor: expected exit 1, got %d (stdout=%q)", code, stdout.String())
	}

	var report DoctorReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal JSON: %v", err)
	}
	if report.Ready {
		t.Fatal("expected Ready == false for revoked node")
	}
	chk, ok := findCheck(report.Checks, "node_auth")
	if !ok || chk.OK {
		t.Fatalf("expected node_auth ok=false, got %+v (present=%v)", chk, ok)
	}
}

// An event that couldn't be sent is usually sent later, so it isn't "dropped".
func TestDoctorHookErrors(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "Stop")
	var out, errOut bytes.Buffer
	RunDoctor([]string{"--harness", "claude-code"}, &out, &errOut)
	if !strings.Contains(out.String(), "1 hook error(s)") || strings.Contains(out.String(), "dropped") {
		t.Errorf("doctor says:\n%s", out.String())
	}
}
