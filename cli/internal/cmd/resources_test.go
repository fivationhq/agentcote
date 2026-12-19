package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
)

func TestProbeLocalResourcesSecretFreeAndLocalModels(t *testing.T) {
	ollamaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{
					{"name": "qwen2.5-coder:32b", "size": int64(20) << 30},
					{"name": "llama3.1:8b", "size": int64(5) << 30},
				},
			})
		case "/api/ps":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{{"name": "qwen2.5-coder:32b"}},
			})
		}
	}))
	defer ollamaSrv.Close()

	lmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{"id": "deepseek-r1-distill-qwen-14b"}},
		})
	}))
	defer lmSrv.Close()

	origOllama, origLM := ollamaBaseURL, lmStudioBaseURL
	ollamaBaseURL = ollamaSrv.URL
	lmStudioBaseURL = lmSrv.URL
	t.Cleanup(func() {
		ollamaBaseURL = origOllama
		lmStudioBaseURL = origLM
	})

	const sentinelSecret = "sk-ant-never-leak-this-secret-value-12345"
	t.Setenv("ANTHROPIC_API_KEY", sentinelSecret)

	report := ProbeLocalResources()
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), sentinelSecret) {
		t.Fatalf("SECURITY: ProbeLocalResources leaked env var value!")
	}

	foundAnthropic := false
	for _, a := range report.APIAccess {
		if a.Provider == "Anthropic API" && a.Configured {
			foundAnthropic = true
		}
	}
	if !foundAnthropic {
		t.Fatalf("expected Anthropic API configured=true, got %+v", report.APIAccess)
	}
	if len(report.LocalModels) != 3 {
		t.Fatalf("expected 3 local models (2 ollama + 1 lmstudio), got %+v", report.LocalModels)
	}
	loadedFound := false
	for _, m := range report.LocalModels {
		if m.Runtime == "ollama" && m.Name == "qwen2.5-coder:32b" && m.Loaded {
			loadedFound = true
		}
	}
	if !loadedFound {
		t.Fatalf("expected qwen2.5-coder:32b marked loaded=true, got %+v", report.LocalModels)
	}
}

func TestResourcesAddQuotaMemoryAndClaimCLI(t *testing.T) {
	var lastReport map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "tok-1"})
		case "/api/cote/resources/report":
			_ = json.NewDecoder(r.Body).Decode(&lastReport)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		case "/api/cote/memory":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entries": []map[string]any{
					{"id": "m1", "key": "signoff", "category": "rule", "body": "Use -s", "owner_verified": true},
				},
			})
		case "/api/cote/memory/propose":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"entry": map[string]any{"id": "m2", "key": "d1-eu", "category": "decision", "body": "EU only", "owner_verified": false, "status": "proposed"},
			})
		case "/api/cote/claim":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"claim": map[string]any{"id": "c1", "resource": "branch:main", "expires_at": "2027-01-01T00:00:00Z"},
			})
		case "/api/cote/claim/release":
			_ = json.NewEncoder(w).Encode(map[string]any{"released": 1})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	setupCollabCLIEnv(t, srv.URL, config.CollabInfo)

	var out, errBuf bytes.Buffer
	// 1. cote resources add (Google Colab credit from session memory)
	if code := RunResources([]string{
		"add", "--category", "cloud", "--name", "Google Colab", "--credits", "84 CU", "--in-use", "--refresh-min", "60", "--source", "session",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("resources add failed: %d %s", code, errBuf.String())
	}
	items, _ := lastReport["session_items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["credits"] != "84 CU" {
		t.Fatalf("expected session_items with 84 CU, got %+v", lastReport)
	}

	// 2. cote resources quota (Antigravity quota + duration reset)
	out.Reset()
	errBuf.Reset()
	if code := RunResources([]string{
		"quota", "--harness", "antigravity", "--plan", "Pro", "--remaining", "85", "--resets", "3h30m", "--source", "session",
	}, &out, &errBuf); code != 0 {
		t.Fatalf("resources quota failed: %d %s", code, errBuf.String())
	}
	quotas, _ := lastReport["quotas"].([]any)
	if len(quotas) != 1 {
		t.Fatalf("expected 1 quota, got %+v", lastReport)
	}
	if _, err := time.Parse(time.RFC3339, quotas[0].(map[string]any)["reset_at"].(string)); err != nil {
		t.Fatalf("expected RFC3339 reset_at, got %v", quotas[0])
	}
	if _, has := quotas[0].(map[string]any)["account_fingerprint"]; has {
		t.Fatalf("antigravity keeps no account id, expected no fingerprint, got %v", quotas[0])
	}

	// 2b. A Claude Code quota carries the hashed account id, never the id itself.
	ccDir := t.TempDir()
	t.Setenv("HOME", ccDir)
	t.Setenv("USERPROFILE", ccDir)
	t.Setenv("CLAUDE_CONFIG_DIR", ccDir)
	writeFile(t, filepath.Join(ccDir, ".claude.json"), `{"oauthAccount":{"accountUuid":"11111111-2222-3333-4444-555555555555"}}`)
	if code := RunResources([]string{"quota", "--harness", "Claude", "--plan", "Max", "--used", "40"}, &out, &errBuf); code != 0 {
		t.Fatalf("resources quota (claude-code) failed: %d %s", code, errBuf.String())
	}
	quotas, _ = lastReport["quotas"].([]any)
	if h := quotas[0].(map[string]any)["harness"]; h != "claude-code" {
		t.Fatalf("harness should be sent as claude-code, got %v", h)
	}
	fp, _ := quotas[0].(map[string]any)["account_fingerprint"].(string)
	if fp == "" || fp != accountFingerprint("claude-code") {
		t.Fatalf("expected account_fingerprint %q, got %v", accountFingerprint("claude-code"), quotas[0])
	}
	if strings.Contains(fmt.Sprint(lastReport), "11111111") {
		t.Fatal("raw account id must not leave the machine")
	}

	// 3. cote memory list & propose
	out.Reset()
	if code := RunMemory([]string{"list"}, &out, &errBuf); code != 0 {
		t.Fatalf("memory list failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "[OWNER-VERIFIED rule] signoff") {
		t.Fatalf("unexpected memory list output: %q", out.String())
	}

	out.Reset()
	if code := RunMemory([]string{"propose", "--category", "decision", "d1-eu", "EU", "only"}, &out, &errBuf); code != 0 {
		t.Fatalf("memory propose failed: %d %s", code, errBuf.String())
	}

	// 4. cote claim & release
	out.Reset()
	if code := RunClaim([]string{"branch:main", "--ttl", "30m", "--note", "docs"}, &out, &errBuf); code != 0 {
		t.Fatalf("claim failed: %d %s", code, errBuf.String())
	}
	out.Reset()
	if code := RunClaim([]string{"release", "branch:main"}, &out, &errBuf); code != 0 {
		t.Fatalf("claim release failed: %d %s", code, errBuf.String())
	}
}

func TestResourcesScanSendsMachinePolicy(t *testing.T) {
	var lastReport map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			_ = json.NewEncoder(w).Encode(map[string]any{"token": "tok-1"})
		case "/api/cote/resources/report":
			_ = json.NewDecoder(r.Body).Decode(&lastReport)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	setupCollabCLIEnv(t, srv.URL, config.CollabInfo)

	origOllama, origLM := ollamaBaseURL, lmStudioBaseURL
	ollamaBaseURL, lmStudioBaseURL = "http://127.0.0.1:1", "http://127.0.0.1:1"
	t.Cleanup(func() { ollamaBaseURL, lmStudioBaseURL = origOllama, origLM })

	var out, errBuf bytes.Buffer
	if code := RunResources([]string{"scan", "--push"}, &out, &errBuf); code != 0 {
		t.Fatalf("scan failed: %d %s", code, errBuf.String())
	}
	mp, _ := lastReport["machine_policy"].(map[string]any)
	if mp["collab_ceiling"] != config.CollabInfo || mp["remote_collab_change"] != "confirm" {
		t.Fatalf("machine_policy wrong: %+v", lastReport)
	}
	if aa, _ := mp["auto_allowed"].([]any); len(aa) != 0 {
		t.Fatalf("auto_allowed must be empty: %+v", mp)
	}
}

func TestParseResetTimestampAcceptsDays(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	for in, want := range map[string]string{
		"2d":    "2026-12-19T12:00:00Z",
		"1d12h": "2026-12-19T00:00:00Z",
		"3h30m": "2026-12-17T15:30:00Z",
		"7d":    "2026-12-24T12:00:00Z",
	} {
		got, err := parseResetTimestamp(in, now)
		if err != nil || got != want {
			t.Fatalf("%s: got %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"d", "xd", "2dx", "0d", "-1d", "400d"} {
		if _, err := parseResetTimestamp(bad, now); err == nil {
			t.Fatalf("%s: expected error", bad)
		}
	}
}

func TestScanSeparatesHostedOllamaModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			_, _ = w.Write([]byte(`{"models":[
				{"name":"demo-local:8b","size":5368709120},
				{"name":"demo-hosted:latest","size":367,"remote_model":"demo-hosted","remote_host":"https://example.com:443"}]}`))
		}
	}))
	defer srv.Close()
	origOllama, origLM := ollamaBaseURL, lmStudioBaseURL
	ollamaBaseURL, lmStudioBaseURL = srv.URL, "http://127.0.0.1:1"
	t.Cleanup(func() { ollamaBaseURL, lmStudioBaseURL = origOllama, origLM })

	var out, errOut strings.Builder
	if code := RunResources([]string{"scan"}, &out, &errOut); code != 0 {
		t.Fatalf("scan: %d %s", code, errOut.String())
	}
	for _, want := range []string{"Local LLM models: 1\n  - ollama: demo-local:8b\n", "Hosted models (run in the cloud): 1\n  - ollama: demo-hosted:latest\n"} {
		if !strings.Contains(out.String(), want) {
			t.Fatalf("missing %q in:\n%s", want, out.String())
		}
	}

	raw, _ := json.Marshal(ProbeLocalResources().LocalModels)
	want := `[{"runtime":"ollama","name":"demo-local:8b","size_gb":"5.0 GB"},{"runtime":"ollama","name":"demo-hosted:latest","hosted":true}]`
	if string(raw) != want {
		t.Fatalf("report:\n got %s\nwant %s", raw, want)
	}
}
