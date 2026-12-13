package itest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestTwoWayClaudeCodeHooksEndToEnd builds the real `cote` binary and exercises
// outbound + inbound Claude Code hooks, monitor-mode silence, control-mode
// Stop-hook injection + ack + dedup, and `cote doctor --smoke` against a real
// PocketBase hub with zero mocks.
func TestTwoWayClaudeCodeHooksEndToEnd(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2F8F74",
		"status_interval_min": 30,
	})

	// Build real `cote` binary into t.TempDir().
	tmp := t.TempDir()
	coteBin := filepath.Join(tmp, "cote")
	cliDir := filepath.Clean(filepath.Join("..", "..", "cli"))
	buildCmd := exec.Command("go", "build", "-o", coteBin, "./cmd/cote")
	buildCmd.Dir = cliDir
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build cote failed: %v\n%s", err, string(out))
	}

	// Enroll a real claude-code node via /api/cote/enroll/{start,approve,poll}.
	stStart, startBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-e2e-host",
		"harness": "claude-code",
	})
	if stStart != http.StatusOK {
		t.Fatalf("enroll/start failed: %d %v", stStart, startBody)
	}
	enrollID := startBody["enroll_id"].(string)
	code := startBody["code"].(string)
	pollSecret := startBody["poll_secret"].(string)

	stApp, appBody := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          code,
		"workspace_ids": []string{wsID},
	})
	if stApp != http.StatusOK {
		t.Fatalf("enroll/approve failed: %d %v", stApp, appBody)
	}

	stPoll, pollBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": pollSecret,
	})
	if stPoll != http.StatusOK || pollBody["status"] != "approved" {
		t.Fatalf("enroll/poll failed: %d %v", stPoll, pollBody)
	}
	creds := pollBody["credentials"].([]any)
	cred := creds[0].(map[string]any)
	nodeID := cred["node_id"].(string)
	nodeIdentity := cred["identity"].(string)
	nodePassword := cred["password"].(string)

	// Prepare isolated CLI config, secrets (file backend), rules, and project dir.
	xdgConfig := filepath.Join(tmp, "xdg-config")
	xdgState := filepath.Join(tmp, "xdg-state")
	cfgDir := filepath.Join(xdgConfig, "agentcote")
	projDir := filepath.Join(tmp, "demo-e2e-repo")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatalf("mkdir cfgDir: %v", err)
	}
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir projDir: %v", err)
	}

	cfgJSON := map[string]any{
		"default": "prod",
		"profiles": map[string]any{
			"prod": map[string]any{
				"hub_url":  hub.URL,
				"mode_cap": "monitor",
				"nodes": map[string]any{
					"claude-code/Acme": map[string]any{
						"node_id":        nodeID,
						"identity":       nodeIdentity,
						"workspace_id":   wsID,
						"workspace_name": "Acme",
					},
				},
			},
		},
	}
	cfgBytes, _ := json.MarshalIndent(cfgJSON, "", "  ")
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), cfgBytes, 0o600); err != nil {
		t.Fatalf("write config.json: %v", err)
	}
	secBytes, _ := json.Marshal(map[string]string{
		"claude-code/" + nodeID: nodePassword,
	})
	if err := os.WriteFile(filepath.Join(cfgDir, "secrets.json"), secBytes, 0o600); err != nil {
		t.Fatalf("write secrets.json: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "rules.yaml"), []byte("- match: \"*\"\n  workspace: Acme\n"), 0o600); err != nil {
		t.Fatalf("write rules.yaml: %v", err)
	}
	// Mark claude plugin installed via COTE_CLAUDE_PLUGINS_FILE so `cote doctor --smoke` passes all required checks.
	pluginsFile := filepath.Join(tmp, "installed_plugins.json")
	if err := os.WriteFile(pluginsFile, []byte(`{"plugins":{"agentcote@agentcote-local":[]}}`), 0o600); err != nil {
		t.Fatalf("write plugins file: %v", err)
	}

	runCote := func(stdin string, args ...string) (string, string, error) {
		cmd := exec.Command(coteBin, args...)
		cmd.Dir = projDir
		cmd.Env = append(os.Environ(),
			"XDG_CONFIG_HOME="+xdgConfig,
			"XDG_STATE_HOME="+xdgState,
			"COTE_SECRETS_BACKEND=file",
			"COTE_CLAUDE_PLUGINS_FILE="+pluginsFile,
			"NO_PROXY=127.0.0.1,localhost",
		)
		cmd.Stdin = strings.NewReader(stdin)
		var out, errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		err := cmd.Run()
		return out.String(), errBuf.String(), err
	}

	// 1. Outbound SessionStart hook -> creates session in PocketBase
	if out, errOut, err := runCote(`{"session_id":"e2e-twoway-1"}`, "emit", "--harness", "claude-code", "--from-hook", "SessionStart"); err != nil || out != "" {
		t.Fatalf("SessionStart failed: err=%v out=%q stderr=%q", err, out, errOut)
	}

	// 2. Outbound PreToolUse (AskUserQuestion) -> session needs_you + open request
	qIn := `{"session_id":"e2e-twoway-1","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Use held-out split?","options":[{"label":"Yes"},{"label":"No"}]}]}}`
	if out, errOut, err := runCote(qIn, "emit", "--harness", "claude-code", "--from-hook", "PreToolUse"); err != nil || out != "" {
		t.Fatalf("PreToolUse failed: err=%v out=%q stderr=%q", err, out, errOut)
	}

	// Locate the created session record in PocketBase
	_, sessList := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records", nil)
	items := sessList["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 session, got %d: %v", len(items), items)
	}
	sessRec := items[0].(map[string]any)
	sessID := sessRec["id"].(string)
	if sessRec["state"] != "needs_you" {
		t.Fatalf("expected session state=needs_you, got %v", sessRec["state"])
	}

	// 3. Owner queues answer + next-turn instruction via POST /api/cote/message
	m1St, m1Body := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "answer",
		"choice":     "Yes",
		"body":       "Yes",
	})
	if m1St != http.StatusOK {
		t.Fatalf("owner answer message failed: %d %v", m1St, m1Body)
	}
	m2St, m2Body := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "Then run the benchmark and summarize results.",
	})
	if m2St != http.StatusOK {
		t.Fatalf("owner instruct message failed: %d %v", m2St, m2Body)
	}
	msg1ID := m1Body["message_id"].(string)
	msg2ID := m2Body["message_id"].(string)

	// 4. In monitor mode (default): Stop-hook `cote inbox --from-stop-hook` MUST stay silent and NOT lease!
	if out, errOut, err := runCote(`{"session_id":"e2e-twoway-1"}`, "inbox", "--harness", "claude-code", "--from-stop-hook"); err != nil || out != "" {
		t.Fatalf("expected empty stdout in monitor mode, got err=%v out=%q stderr=%q", err, out, errOut)
	}
	_, m1AfterMonitor := hub.Super.Do(http.MethodGet, "/api/collections/messages/records/"+msg1ID, nil)
	if m1AfterMonitor["status"] != "queued" {
		t.Fatalf("expected message to remain queued in monitor mode, got %v", m1AfterMonitor["status"])
	}

	// 5. Switch local mode to control -> Stop-hook `cote inbox --from-stop-hook` injects both messages and acks them!
	if _, errOut, err := runCote("", "mode", "set", "control"); err != nil {
		t.Fatalf("cote mode set control failed: %v stderr=%s", err, errOut)
	}
	stopOut, stopErr, err := runCote(`{"session_id":"e2e-twoway-1"}`, "inbox", "--harness", "claude-code", "--from-stop-hook")
	if err != nil {
		t.Fatalf("cote inbox --from-stop-hook in control mode failed: %v stderr=%s", err, stopErr)
	}
	var hookResp struct {
		Decision string `json:"decision"`
		Reason   string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(stopOut)), &hookResp); err != nil {
		t.Fatalf("invalid Stop-hook JSON %q: %v", stopOut, err)
	}
	if hookResp.Decision != "block" || !strings.Contains(hookResp.Reason, "Yes") || !strings.Contains(hookResp.Reason, "run the benchmark") {
		t.Fatalf("unexpected Stop-hook response: %+v", hookResp)
	}

	// Both messages must now be `acked` in PocketBase
	_, m1Acked := hub.Super.Do(http.MethodGet, "/api/collections/messages/records/"+msg1ID, nil)
	_, m2Acked := hub.Super.Do(http.MethodGet, "/api/collections/messages/records/"+msg2ID, nil)
	if m1Acked["status"] != "acked" || m2Acked["status"] != "acked" {
		t.Fatalf("expected both messages acked, got m1=%v m2=%v", m1Acked["status"], m2Acked["status"])
	}

	// 6. Second Stop-hook immediately after -> empty stdout (zero duplicate delivery)
	if out2, errOut2, err := runCote(`{"session_id":"e2e-twoway-1"}`, "inbox", "--harness", "claude-code", "--from-stop-hook"); err != nil || out2 != "" {
		t.Fatalf("expected empty stdout on second Stop-hook, got err=%v out=%q stderr=%q", err, out2, errOut2)
	}

	// 7. Run `cote doctor --smoke --harness claude-code` -> passes and cleans up its temporary smoke session
	smokeOut, smokeErr, err := runCote("", "doctor", "--smoke", "--harness", "claude-code")
	if err != nil {
		t.Fatalf("cote doctor --smoke failed: %v\nstdout:\n%s\nstderr:\n%s", err, smokeOut, smokeErr)
	}

	// 8. SessionEnd hook -> marks e2e-twoway-1 ended
	if out, errOut, err := runCote(`{"session_id":"e2e-twoway-1"}`, "emit", "--harness", "claude-code", "--from-hook", "SessionEnd"); err != nil || out != "" {
		t.Fatalf("SessionEnd failed: err=%v out=%q stderr=%q", err, out, errOut)
	}
	_, sessFinal := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	if sessFinal["state"] != "ended" {
		t.Fatalf("expected session state=ended after SessionEnd, got %v", sessFinal["state"])
	}
}
