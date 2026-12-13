package cmd

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

func TestRulesInitAddList(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	if code := RunRules([]string{"init", "--workspace", "ask"}, &stdout, &stderr); code != 0 {
		t.Fatalf("rules init failed (%d): %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunRules([]string{"add", "--match", "github.com/acme/*", "--workspace", "Acme"}, &stdout, &stderr); code != 0 {
		t.Fatalf("rules add failed (%d): %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunRules([]string{"list"}, &stdout, &stderr); code != 0 {
		t.Fatalf("rules list failed (%d): %s", code, stderr.String())
	}
	listOut := stdout.String()
	acmeIdx := strings.Index(listOut, "github.com/acme/*")
	starIdx := strings.Index(listOut, "ask")
	if acmeIdx < 0 || starIdx < 0 || acmeIdx > starIdx {
		t.Fatalf("expected github.com/acme/* before catch-all ask rule, got:\n%s", listOut)
	}

	loaded, err := rules.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	if ws, ok := rules.Resolve(loaded, "/tmp/demo-api", "github.com/acme/demo-api"); !ok || ws != "Acme" {
		t.Fatalf("expected Acme, got (%q, %v)", ws, ok)
	}
	if ws, ok := rules.Resolve(loaded, "/tmp/other", ""); ok || ws != "" {
		t.Fatalf("expected ask (\"\", false), got (%q, %v)", ws, ok)
	}
}

func TestRulesModeOverrideAndInboxEnforcement(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	repoDir := t.TempDir()
	origWD, _ := os.Getwd()
	if err := os.Chdir(repoDir); err != nil {
		t.Fatalf("chdir: %v", err)
	}
	defer func() { _ = os.Chdir(origWD) }()

	// Add a rule with --mode monitor for repoDir
	var out, errBuf bytes.Buffer
	if code := RunRules([]string{"add", "--match", "*", "--workspace", "Personal", "--mode", "monitor"}, &out, &errBuf); code != 0 {
		t.Fatalf("rules add --mode monitor failed: %d %s", code, errBuf.String())
	}
	out.Reset()
	if code := RunRules([]string{"list"}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "[mode: monitor]") {
		t.Fatalf("expected [mode: monitor] in rules list, got %q", out.String())
	}

	httpHits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpHits++
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"token":"tok","record":{"id":"n1"}}`))
		case "/api/cote/lease":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"session_id":"s1","lease_gen":"g1","messages":[]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Profile is control, but rule overrides to monitor -> ZERO HTTP calls!
	cfg := &config.Config{
		Default: "default",
		Profiles: map[string]config.Profile{
			"default": {
				HubURL:  srv.URL,
				ModeCap: config.ModeControl,
				Nodes: map[string]config.NodeRef{
					"claude-code/n1": {NodeID: "n1", Identity: "n1@local", WorkspaceID: "ws1", WorkspaceName: "Personal"},
				},
			},
		},
	}
	_ = cfg.Save()
	_ = secrets.Store("claude-code/n1", "pw")

	out.Reset()
	errBuf.Reset()
	if code := RunInbox([]string{"--session-id", "s1"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("inbox failed: %d %s", code, errBuf.String())
	}
	if httpHits != 0 {
		t.Fatalf("expected 0 HTTP hits when rule overrides mode to monitor, got %d", httpHits)
	}

	// Now flip: profile is monitor, rule overrides to control -> inbox hits /api/cote/lease!
	p := cfg.Profiles["default"]
	p.ModeCap = config.ModeMonitor
	cfg.Profiles["default"] = p
	_ = cfg.Save()

	_ = os.Remove(filepath.Join(config.ConfigDir(), "rules.yaml"))
	out.Reset()
	if code := RunRules([]string{"add", "--match", "*", "--workspace", "Personal", "--mode", "control"}, &out, &errBuf); code != 0 {
		t.Fatalf("rules add --mode control failed: %d %s", code, errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	if code := RunInbox([]string{"--session-id", "s1"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("inbox with rule control override failed: %d %s", code, errBuf.String())
	}
	if httpHits == 0 {
		t.Fatalf("expected HTTP calls when rule overrides mode to control")
	}

	// cote mode shows effective mode
	out.Reset()
	if code := RunMode([]string{}, &out, &errBuf); code != 0 || !strings.Contains(out.String(), "effective mode (current directory): control") {
		t.Fatalf("expected effective mode in `cote mode`, got %q", out.String())
	}
}
