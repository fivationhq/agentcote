package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestHeadlessTokenAndProxyModes(t *testing.T) {
	var gotTokenHeader string
	var gotAuthHeader string
	var gotEvents int
	var gotLeases int
	var gotAcks int

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotTokenHeader = r.Header.Get("X-Cote-Node-Token")
		gotAuthHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/health":
			_, _ = w.Write([]byte(`{"code":200}`))
		case "/api/cote/me":
			_, _ = w.Write([]byte(`{"node_id":"node-hl-1","workspace":"ws-acme","workspace_name":"Acme","status_interval_min":7}`))
		case "/api/cote/project":
			_, _ = w.Write([]byte(`{"project_id":"proj-hl-1"}`))
		case "/api/cote/event":
			gotEvents++
			_, _ = w.Write([]byte(`{"ok":true,"status_interval_min":7}`))
		case "/api/cote/lease":
			gotLeases++
			_, _ = w.Write([]byte(`{"session_id":"s1","lease_gen":"g1","messages":[{"id":"m1","kind":"instruct","body":"Cloud task","seq":1}]}`))
		case "/api/cote/ack":
			gotAcks++
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Completely empty config/state dirs (zero config.json, zero rules.yaml, zero Keychain)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_NO_UPDATE_CHECK", "1")
	projDir := t.TempDir()
	origWd, _ := os.Getwd()
	_ = os.Chdir(projDir)
	t.Cleanup(func() { _ = os.Chdir(origWd) })

	// 1. Token mode (COTE_NODE_TOKEN -> X-Cote-Node-Token header)
	t.Setenv("COTE_HUB_URL", srv.URL)
	t.Setenv("COTE_NODE_TOKEN", "cote_nt_testtoken1234567890")
	t.Setenv("COTE_AUTH_MODE", "")
	t.Setenv("COTE_MODE", "control")

	var out, errBuf bytes.Buffer
	if code := RunDoctor([]string{"--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("headless doctor failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	if gotTokenHeader != "cote_nt_testtoken1234567890" || gotAuthHeader != "" {
		t.Fatalf("expected X-Cote-Node-Token header only, got token=%q auth=%q", gotTokenHeader, gotAuthHeader)
	}

	out.Reset()
	if code := RunAdd([]string{"--title", "Cloud Demo"}, strings.NewReader(""), &out, &errBuf); code != 0 {
		t.Fatalf("headless add failed: code=%d err=%s", code, errBuf.String())
	}

	// Antigravity Stop hook in headless control mode -> {"decision":"continue",...}
	out.Reset()
	errBuf.Reset()
	if code := RunInbox([]string{"--harness", "antigravity", "--from-stop-hook"}, strings.NewReader(`{"conversationId":"agy-hl-1"}`), &out, &errBuf); code != 0 {
		t.Fatalf("headless agy inbox failed: code=%d err=%s", code, errBuf.String())
	}
	var stopOut struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal(out.Bytes(), &stopOut); err != nil || stopOut.Decision != "continue" || !strings.Contains(stopOut.Reason, "Cloud task") {
		t.Fatalf("expected Antigravity continue decision, got %q (err=%v)", out.String(), err)
	}
	if gotLeases != 1 || gotAcks != 1 {
		t.Fatalf("expected 1 lease and 1 ack, got leases=%d acks=%d", gotLeases, gotAcks)
	}

	// 2. Proxy mode (Antigravity Network Secrets -> zero auth headers sent by CLI)
	t.Setenv("COTE_AUTH_MODE", "proxy")
	t.Setenv("COTE_NODE_TOKEN", "")
	out.Reset()
	if code := RunEmit([]string{"--harness", "antigravity", "--from-hook", "SessionStart"}, strings.NewReader(`{"conversationId":"agy-proxy-1"}`), &out); code != 0 {
		t.Fatalf("headless proxy emit failed: %d", code)
	}
	if gotEvents != 1 || gotTokenHeader != "" || gotAuthHeader != "" {
		t.Fatalf("expected 1 event with zero auth headers in proxy mode, got events=%d token=%q auth=%q", gotEvents, gotTokenHeader, gotAuthHeader)
	}
}
