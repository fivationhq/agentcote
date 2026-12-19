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
	"agentcote/cli/internal/secrets"
)

// outcomeRepo enrolls workstation-a for Acme and moves into a demo repo. propose answers the new
// route; nil means a hub that doesn't have it.
func outcomeRepo(t *testing.T, propose func(w http.ResponseWriter, body map[string]any)) (requests *int) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")
	repo := filepath.Join(tmp, "demo-api")
	initTestGitRepo(t, repo, "git@github.com:Acme/demo-api.git")

	requests = new(int)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*requests++
		switch {
		case r.URL.Path == "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": makeCmdTestJWT("node-acme"), "record": map[string]any{"id": "node-acme"}})
		case r.URL.Path == "/api/cote/portfolio/propose" && propose != nil:
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			propose(w, body)
		default: // PocketBase's generic 404
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"data":{},"message":"The requested resource wasn't found.","status":404}`))
		}
	}))
	t.Cleanup(srv.Close)

	if err := secrets.Store("codex/node-acme", "demo-pw"); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{Default: "prod", Profiles: map[string]config.Profile{"prod": {
		HubURL: srv.URL, ModeCap: config.ModeMonitor,
		Nodes: map[string]config.NodeRef{"codex/ws-acme": {NodeID: "node-acme", Identity: "node-acme@nodes.local", WorkspaceID: "ws-acme", WorkspaceName: "Acme"}},
	}}}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.ConfigDir(), "rules.yaml"), []byte("- match: \"github.com/acme/*\"\n  workspace: Acme\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	return requests
}

func runOutcome(args ...string) (code int, out, errOut string) {
	var stdout, stderr bytes.Buffer
	code = RunOutcome(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestOutcomeSuggests(t *testing.T) {
	var got map[string]any
	outcomeRepo(t, func(w http.ResponseWriter, body map[string]any) {
		got = body
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	code, out, errOut := runOutcome("dropped", "--reason", "too_hard", "--note", "Model lost track of albums")
	if code != 0 || out != "Suggested: dropped. The owner confirms it on the Portfolio page.\n" {
		t.Fatalf("code %d out %q err %q", code, out, errOut)
	}
	want := map[string]any{"project_key": "github.com/acme/demo-api", "state": "dropped", "reason": "too_hard", "note": "Model lost track of albums"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %v, want %v", k, got[k], v)
		}
	}
	if code, _, errOut = runOutcome("--note", "Sent", "done"); code != 0 || got["state"] != "done" {
		t.Errorf("flags first: code %d err %q body %v", code, errOut, got)
	}
}

func TestOutcomeRefusedByHub(t *testing.T) {
	outcomeRepo(t, func(w http.ResponseWriter, _ map[string]any) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":"project_not_found"}`))
	})
	if code, _, errOut := runOutcome("done"); code != 1 || errOut != "error: this project is not on the hub yet: run `cote add` first\n" {
		t.Errorf("code %d err %q", code, errOut)
	}
	outcomeRepo(t, func(w http.ResponseWriter, _ map[string]any) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"secret_rejected"}`))
	})
	if code, _, errOut := runOutcome("done", "--note", "x"); code != 1 || !strings.Contains(errOut, "secret_rejected") {
		t.Errorf("code %d err %q", code, errOut)
	}
}

func TestOutcomeOnOlderHub(t *testing.T) {
	outcomeRepo(t, nil)
	if code, out, errOut := runOutcome("done"); code != 1 || out != "" || !strings.Contains(errOut, "upgrade the hub") {
		t.Errorf("code %d out %q err %q", code, out, errOut)
	}
}

func TestOutcomeChecksArgumentsFirst(t *testing.T) {
	requests := outcomeRepo(t, nil)
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "paused, dropped or done"},
		{[]string{"finished"}, "paused, dropped or done"},
		{[]string{"active"}, "paused, dropped or done"},
		{[]string{"done", "now"}, "paused, dropped or done"},
		{[]string{"dropped", "--reason", "bored"}, "too_hard, too_expensive, waiting, no_demand, no_time, replaced, other"},
	} {
		if code, _, errOut := runOutcome(c.args...); code != 2 || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: code %d err %q", c.args, code, errOut)
		}
	}
	if *requests != 0 {
		t.Errorf("sent %d requests for bad arguments", *requests)
	}
}
