package itest

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestNodeTelemetryAndRenamePrune(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	wsID := mustCreate(t, owner, "workspaces", map[string]any{
		"name":                "TelemetryWS",
		"status_interval_min": 15,
	})
	nodeClient, nodeID := hub.NewNode(t, wsID)

	// 1. GET /api/cote/me with X-Cote-Mode and X-Cote-Version headers
	status, body := nodeClient.DoWithHeaders(http.MethodGet, "/api/cote/me", nil, map[string]string{
		"X-Cote-Mode":    "monitor",
		"X-Cote-Version": "1.2.3",
	})
	if status != http.StatusOK {
		t.Fatalf("GET /api/cote/me failed: %d %v", status, body)
	}
	_, nodeRec := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	if nodeRec["mode_cap"] != "monitor" || nodeRec["cli_version"] != "1.2.3" {
		t.Fatalf("expected telemetry monitor/1.2.3 from /me, got mode_cap=%v cli_version=%v", nodeRec["mode_cap"], nodeRec["cli_version"])
	}

	// 2. POST /api/cote/event updates telemetry when changed
	status, body = nodeClient.DoWithHeaders(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-telem-1",
		"project_key":        "repo/telem",
		"type":               "session.start",
		"payload":            map[string]any{"text": "hi"},
	}, map[string]string{
		"X-Cote-Mode":    "control",
		"X-Cote-Version": "1.3.0-beta",
	})
	if status != http.StatusOK {
		t.Fatalf("POST /api/cote/event failed: %d %v", status, body)
	}
	_, nodeRec = hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	if nodeRec["mode_cap"] != "control" || nodeRec["cli_version"] != "1.3.0-beta" {
		t.Fatalf("expected telemetry control/1.3.0-beta from /event, got mode_cap=%v cli_version=%v", nodeRec["mode_cap"], nodeRec["cli_version"])
	}

	// 3. POST /api/cote/node/update (owner-only rename)
	nStatus, _ := nodeClient.Do(http.MethodPost, "/api/cote/node/update", map[string]any{
		"node_id": nodeID,
		"label":   "Unauthorized",
	})
	if nStatus != http.StatusForbidden {
		t.Fatalf("expected 403 for node calling /node/update, got %d", nStatus)
	}
	uStatus, uBody := owner.Do(http.MethodPost, "/api/cote/node/update", map[string]any{
		"node_id": nodeID,
		"label":   "  MacBook Pro M4  ",
	})
	if uStatus != http.StatusOK || uBody["label"] != "MacBook Pro M4" {
		t.Fatalf("expected 200 with trimmed label, got %d %v", uStatus, uBody)
	}
	_, nodeRec = hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	if nodeRec["label"] != "MacBook Pro M4" {
		t.Fatalf("expected persisted node label, got %v", nodeRec["label"])
	}

	// 4. POST /api/cote/nodes/prune-revoked
	// Create two additional nodes: one revoked WITH an active session (must NOT be pruned),
	// one revoked with NO active sessions (only an ended session, MUST be pruned).
	_, revActiveID := hub.NewNode(t, wsID)
	_, revIdleID := hub.NewNode(t, wsID)

	projID := mustCreate(t, owner, "projects", map[string]any{
		"workspace": wsID,
		"key":       "repo/prune-check",
		"title":     "Prune Check",
		"env":       "dev",
	})
	mustCreate(t, hub.Super, "sessions", map[string]any{
		"node":               revActiveID,
		"project":            projID,
		"harness_session_id": "active-on-revoked",
		"state":              "working",
	})
	mustCreate(t, hub.Super, "sessions", map[string]any{
		"node":               revIdleID,
		"project":            projID,
		"harness_session_id": "ended-on-revoked",
		"state":              "ended",
	})

	owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": revActiveID})
	owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": revIdleID})

	pStatus, pBody := owner.Do(http.MethodPost, "/api/cote/nodes/prune-revoked", nil)
	if pStatus != http.StatusOK {
		t.Fatalf("prune-revoked failed: %d %v", pStatus, pBody)
	}
	if pruned, _ := pBody["pruned"].(float64); pruned != 1 {
		t.Fatalf("expected pruned=1, got %v", pBody)
	}

	// revIdleID must be gone, revActiveID must remain
	g1, _ := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+revIdleID, nil)
	if g1 != http.StatusNotFound {
		t.Fatalf("expected revIdleID to be deleted (404), got %d", g1)
	}
	g2, _ := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+revActiveID, nil)
	if g2 != http.StatusOK {
		t.Fatalf("expected revActiveID with active session to remain (200), got %d", g2)
	}
}

func TestClearStaleSessions(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	ws1 := mustCreate(t, owner, "workspaces", map[string]any{"name": "WS1", "status_interval_min": 15})
	ws2 := mustCreate(t, owner, "workspaces", map[string]any{"name": "WS2", "status_interval_min": 15})
	_, node1 := hub.NewNode(t, ws1)
	_, node2 := hub.NewNode(t, ws2)

	p1 := mustCreate(t, owner, "projects", map[string]any{"workspace": ws1, "key": "p1", "title": "P1", "env": "dev"})
	p2 := mustCreate(t, owner, "projects", map[string]any{"workspace": ws2, "key": "p2", "title": "P2", "env": "dev"})

	s1 := mustCreate(t, hub.Super, "sessions", map[string]any{"node": node1, "project": p1, "harness_session_id": "st-1", "state": "stale"})
	s2 := mustCreate(t, hub.Super, "sessions", map[string]any{"node": node2, "project": p2, "harness_session_id": "st-2", "state": "stale"})
	sWork := mustCreate(t, hub.Super, "sessions", map[string]any{"node": node1, "project": p1, "harness_session_id": "wk-1", "state": "working"})
	req1 := mustCreate(t, hub.Super, "requests", map[string]any{"session": s1, "kind": "question", "summary": "open?", "status": "open"})

	// Clear stale only in ws1
	st, body := owner.Do(http.MethodPost, "/api/cote/sessions/clear-stale", map[string]any{"workspace_id": ws1})
	if st != http.StatusOK || body["ended"] != float64(1) {
		t.Fatalf("expected ended=1 for ws1, got %d %v", st, body)
	}

	_, rS1 := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+s1, nil)
	_, rS2 := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+s2, nil)
	_, rSW := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sWork, nil)
	_, rReq1 := hub.Super.Do(http.MethodGet, "/api/collections/requests/records/"+req1, nil)

	if rS1["state"] != "ended" {
		t.Fatalf("expected s1 ended, got %v", rS1["state"])
	}
	if rReq1["status"] != "closed" {
		t.Fatalf("expected open request on s1 closed, got %v", rReq1["status"])
	}
	if rS2["state"] != "stale" {
		t.Fatalf("expected s2 still stale, got %v", rS2["state"])
	}
	if rSW["state"] != "working" {
		t.Fatalf("expected working session untouched, got %v", rSW["state"])
	}

	// Clear remaining stale across all workspaces
	st, body = owner.Do(http.MethodPost, "/api/cote/sessions/clear-stale", map[string]any{})
	if st != http.StatusOK || body["ended"] != float64(1) {
		t.Fatalf("expected ended=1 globally, got %d %v", st, body)
	}
	_, rS2 = hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+s2, nil)
	if rS2["state"] != "ended" {
		t.Fatalf("expected s2 ended, got %v", rS2["state"])
	}
}

func TestWorkspaceDeleteGuardAndCascade(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	wsID := mustCreate(t, owner, "workspaces", map[string]any{"name": "DeleteMe", "status_interval_min": 15})
	_, nodeID := hub.NewNode(t, wsID)
	projID := mustCreate(t, owner, "projects", map[string]any{"workspace": wsID, "key": "del/p", "title": "Del P", "env": "dev"})
	sessID := mustCreate(t, hub.Super, "sessions", map[string]any{"node": nodeID, "project": projID, "harness_session_id": "del-s1", "state": "working"})
	mustCreate(t, hub.Super, "events", map[string]any{"session": sessID, "type": "status", "payload": map[string]any{"text": "hi"}})
	mustCreate(t, hub.Super, "requests", map[string]any{"session": sessID, "kind": "question", "summary": "q", "status": "open"})
	mustCreate(t, hub.Super, "messages", map[string]any{"session": sessID, "kind": "instruct", "body": "go", "seq": 1, "status": "queued", "origin": "web"})
	whID := mustCreate(t, owner, "alert_webhooks", map[string]any{
		"name":      "WS Hook",
		"workspace": wsID,
		"kind":      "generic",
		"url":       "https://hooks.example.com/ws",
		"enabled":   true,
	})

	// 1. Mismatched confirm_name -> 400
	st, body := owner.Do(http.MethodPost, "/api/cote/workspace/delete", map[string]any{
		"workspace_id": wsID,
		"confirm_name": "WrongName",
	})
	if st != http.StatusBadRequest {
		t.Fatalf("expected 400 for wrong confirm_name, got %d %v", st, body)
	}

	// 2. Active project without force -> 409 workspace_has_active_projects
	st, body = owner.Do(http.MethodPost, "/api/cote/workspace/delete", map[string]any{
		"workspace_id": wsID,
		"confirm_name": "DeleteMe",
	})
	if st != http.StatusConflict || body["error"] != "workspace_has_active_projects" {
		t.Fatalf("expected 409 workspace_has_active_projects, got %d %v", st, body)
	}

	// 3. Confirmed delete with force=true -> 200 & cascades everything
	st, body = owner.Do(http.MethodPost, "/api/cote/workspace/delete", map[string]any{
		"workspace_id": wsID,
		"confirm_name": "DeleteMe",
		"force":        true,
	})
	if st != http.StatusOK || body["ok"] != true {
		t.Fatalf("expected 200 ok on force delete, got %d %v", st, body)
	}

	for _, check := range []struct {
		col string
		id  string
	}{
		{"workspaces", wsID},
		{"projects", projID},
		{"nodes", nodeID},
		{"sessions", sessID},
		{"alert_webhooks", whID},
	} {
		gSt, _ := hub.Super.Do(http.MethodGet, "/api/collections/"+check.col+"/records/"+check.id, nil)
		if gSt != http.StatusNotFound {
			t.Fatalf("expected %s/%s to be deleted (404), got %d", check.col, check.id, gSt)
		}
	}
}

func TestRevokeOtherSessions(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	oldToken := owner.token

	// Create a pending QR session before revoking others.
	qrSt, qrBody := owner.Do(http.MethodPost, "/api/cote/auth/qr/create", nil)
	if qrSt != http.StatusOK {
		t.Fatalf("qr create failed: %d %v", qrSt, qrBody)
	}
	qrID, _ := qrBody["id"].(string)
	qrCode, _ := qrBody["code"].(string)

	// Call POST /api/cote/account/sessions/revoke-others and inspect Cache-Control header.
	req, err := http.NewRequest(http.MethodPost, hub.URL+"/api/cote/account/sessions/revoke-others", nil)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Authorization", owner.token)
	resp, err := owner.http.Do(req)
	if err != nil {
		t.Fatalf("revoke-others request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from revoke-others, got %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode revoke-others: %v", err)
	}
	newToken, _ := out["token"].(string)
	if newToken == "" || newToken == oldToken {
		t.Fatalf("expected fresh distinct token, got %q", newToken)
	}

	// Old token must now be rejected.
	oldClient := newClient(hub.URL, oldToken)
	oldSt, _ := oldClient.Do(http.MethodGet, "/api/cote/account", nil)
	if oldSt != http.StatusUnauthorized {
		t.Fatalf("expected old token to be rejected (401), got %d", oldSt)
	}

	// New token must work.
	freshClient := newClient(hub.URL, newToken)
	freshSt, _ := freshClient.Do(http.MethodGet, "/api/cote/account", nil)
	if freshSt != http.StatusOK {
		t.Fatalf("expected fresh token to work (200), got %d", freshSt)
	}

	// Pending QR session must have been revoked and cannot be redeemed.
	qSt, qStatusBody := freshClient.Do(http.MethodGet, "/api/cote/auth/qr/status?id="+qrID, nil)
	if qSt != http.StatusOK || qStatusBody["status"] != "revoked" {
		t.Fatalf("expected pending QR to be revoked, got %d %v", qSt, qStatusBody)
	}
	redSt, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"code": qrCode})
	if redSt != http.StatusUnauthorized {
		t.Fatalf("expected revoked QR redeem to fail (401), got %d", redSt)
	}
}

func TestExportRedactionAndSessionsIsolation(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	wsA := mustCreate(t, owner, "workspaces", map[string]any{"name": "Alpha", "status_interval_min": 15})
	wsB := mustCreate(t, owner, "workspaces", map[string]any{"name": "Beta", "status_interval_min": 15})

	nodeA, nodeAID := hub.NewNode(t, wsA)
	nodeB, _ := hub.NewNode(t, wsB)

	// Give nodeA a label & telemetry
	owner.Do(http.MethodPost, "/api/cote/node/update", map[string]any{"node_id": nodeAID, "label": "Alpha-Box"})

	// Create token node to verify api_token_hash is NOT leaked in export
	tokSt, tokBody := owner.Do(http.MethodPost, "/api/cote/node/token", map[string]any{
		"machine":      "ci-runner",
		"harness":      "codex",
		"workspace_id": wsA,
	})
	if tokSt != http.StatusOK {
		t.Fatalf("create node token failed: %d %v", tokSt, tokBody)
	}
	rawTok, _ := tokBody["token"].(string)

	// Ingest events on nodeA (question -> open_request) and nodeB
	nodeA.DoWithHeaders(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "alpha-s1",
		"project_key":        "org/alpha-app",
		"type":               "question",
		"payload":            map[string]any{"text": "Deploy now?", "options": []string{"yes", "no"}},
	}, map[string]string{"X-Cote-Mode": "control", "X-Cote-Version": "2.0.0"})

	nodeB.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "beta-s1",
		"project_key":        "org/beta-app",
		"type":               "session.start",
		"payload":            map[string]any{"text": "started"},
	})

	// 1. GET /api/cote/sessions workspace isolation
	// Owner sees both
	st, ownerSess := owner.Do(http.MethodGet, "/api/cote/sessions", nil)
	if st != http.StatusOK {
		t.Fatalf("owner GET /api/cote/sessions failed: %d %v", st, ownerSess)
	}
	allList, _ := ownerSess["sessions"].([]any)
	if len(allList) != 2 {
		t.Fatalf("expected owner to see 2 sessions, got %d", len(allList))
	}

	// Owner filtered by workspace name
	st, filtSess := owner.Do(http.MethodGet, "/api/cote/sessions?workspace=Beta", nil)
	if st != http.StatusOK {
		t.Fatalf("owner filtered sessions failed: %d %v", st, filtSess)
	}
	filtList, _ := filtSess["sessions"].([]any)
	if len(filtList) != 1 {
		t.Fatalf("expected 1 Beta session, got %d", len(filtList))
	}

	// NodeA (even passing ?workspace=Beta!) MUST strictly see only Alpha workspace sessions
	st, nodeASess := nodeA.Do(http.MethodGet, "/api/cote/sessions?workspace=Beta", nil)
	if st != http.StatusOK {
		t.Fatalf("nodeA GET /api/cote/sessions failed: %d %v", st, nodeASess)
	}
	nodeAList, _ := nodeASess["sessions"].([]any)
	if len(nodeAList) != 1 {
		t.Fatalf("expected nodeA to see strictly 1 Alpha session, got %d (%v)", len(nodeAList), nodeAList)
	}
	sMap := nodeAList[0].(map[string]any)
	if sMap["workspace_id"] != wsA || sMap["node_label"] != "Alpha-Box" || sMap["mode_cap"] != "control" {
		t.Fatalf("unexpected session metadata: %v", sMap)
	}
	openReq, _ := sMap["open_request"].(map[string]any)
	if openReq == nil || openReq["summary"] != "Deploy now?" {
		t.Fatalf("expected open_request populated, got %v", sMap["open_request"])
	}

	// Token-auth node also works and is scoped to wsA
	st, tokSess := doWithNodeToken(t, hub.URL, http.MethodGet, "/api/cote/sessions", rawTok, nil)
	if st != http.StatusOK {
		t.Fatalf("token node GET /api/cote/sessions failed: %d %v", st, tokSess)
	}
	if list, _ := tokSess["sessions"].([]any); len(list) != 1 {
		t.Fatalf("expected token node to see 1 wsA session, got %d", len(list))
	}

	// 2. GET /api/cote/export redaction
	req, _ := http.NewRequest(http.MethodGet, hub.URL+"/api/cote/export", nil)
	req.Header.Set("Authorization", owner.token)
	resp, err := owner.http.Do(req)
	if err != nil {
		t.Fatalf("export request failed: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 from /export, got %d", resp.StatusCode)
	}
	if cc := resp.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("expected Cache-Control: no-store on /export, got %q", cc)
	}
	rawExport, _ := io.ReadAll(resp.Body)
	exportStr := string(rawExport)
	for _, forbidden := range []string{"api_token_hash", "tokenKey", "passwordHash", rawTok} {
		if strings.Contains(exportStr, forbidden) {
			t.Fatalf("export leaked forbidden secret/field %q", forbidden)
		}
	}
	var exp map[string]any
	if err := json.Unmarshal(rawExport, &exp); err != nil {
		t.Fatalf("unmarshal export: %v", err)
	}
	for _, key := range []string{"exported_at", "server_version", "workspaces", "projects", "sessions", "recent_events", "recent_messages", "nodes", "audit_logs", "portfolio", "portfolio_sources", "portfolio_log", "work_days"} {
		if _, ok := exp[key]; !ok {
			t.Fatalf("export missing required key %q", key)
		}
	}
	projects := len(exp["projects"].([]any))
	for _, key := range []string{"portfolio", "portfolio_sources", "portfolio_log"} {
		rows := exp[key].([]any)
		if projects == 0 || len(rows) != projects || rows[0].(map[string]any)["id"] == "" {
			t.Fatalf("export %s: %d rows for %d projects", key, len(rows), projects)
		}
	}
}

func TestWebhooksDispatchAndTestRoute(t *testing.T) {
	type receivedHook struct {
		Path        string
		ContentType string
		Title       string
		Body        string
	}
	var mu sync.Mutex
	var received []receivedHook

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		received = append(received, receivedHook{
			Path:        r.URL.Path,
			ContentType: r.Header.Get("Content-Type"),
			Title:       r.Header.Get("Title"),
			Body:        string(b),
		})
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	hub := startHubWithEnv(t, map[string]string{
		"COTE_TEST":      "1",
		"COTE_STALE_MIN": "0",
	})
	owner := hub.NewUser(t)

	wsID := mustCreate(t, owner, "workspaces", map[string]any{"name": "AlertsWS", "status_interval_min": 15})
	nodeClient, _ := hub.NewNode(t, wsID)

	// Create Slack, Discord, ntfy, Generic, and invalid-URL webhooks
	whSlack := mustCreate(t, owner, "alert_webhooks", map[string]any{
		"name":      "Slack",
		"workspace": wsID,
		"kind":      "slack",
		"url":       srv.URL + "/slack",
		"events":    []string{"needs_you"},
		"enabled":   true,
	})
	whNtfy := mustCreate(t, owner, "alert_webhooks", map[string]any{
		"name":      "Ntfy",
		"workspace": wsID,
		"kind":      "ntfy",
		"url":       srv.URL + "/ntfy",
		"events":    []string{"error"},
		"enabled":   true,
	})
	whDiscord := mustCreate(t, owner, "alert_webhooks", map[string]any{
		"name":      "Discord",
		"workspace": wsID,
		"kind":      "discord",
		"url":       srv.URL + "/discord",
		"events":    []string{"stale"},
		"enabled":   true,
	})
	whBadURL := mustCreate(t, owner, "alert_webhooks", map[string]any{
		"name":    "BadHTTP",
		"kind":    "generic",
		"url":     "http://example.com/not-https",
		"events":  []string{"needs_you"},
		"enabled": true,
	})

	// 1. POST /api/cote/webhooks/test on Slack webhook
	st, testBody := owner.Do(http.MethodPost, "/api/cote/webhooks/test", map[string]any{"webhook_id": whSlack})
	if st != http.StatusOK || testBody["ok"] != true || testBody["status_code"] != float64(200) {
		t.Fatalf("expected webhook test ok=true status=200, got %d %v", st, testBody)
	}

	// Invalid plain HTTP non-loopback URL must be rejected
	st, badBody := owner.Do(http.MethodPost, "/api/cote/webhooks/test", map[string]any{"webhook_id": whBadURL})
	if st != http.StatusOK || badBody["ok"] != false || badBody["detail"] != "invalid_url" {
		t.Fatalf("expected invalid_url rejection, got %d %v", st, badBody)
	}

	// 2. Trigger needs_you (Slack) and error (ntfy) via /api/cote/event
	evSt, _ := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "wh-s1",
		"project_key":        "org/wh-proj",
		"type":               "question",
		"payload":            map[string]any{"text": "Need approval"},
	})
	if evSt != http.StatusOK {
		t.Fatalf("event question failed: %d", evSt)
	}
	evSt, _ = nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "wh-s1",
		"project_key":        "org/wh-proj",
		"type":               "error",
		"payload":            map[string]any{"text": "Build crashed"},
	})
	if evSt != http.StatusOK {
		t.Fatalf("event error failed: %d", evSt)
	}

	// 3. Trigger stale (Discord) via /api/cote/test/run-cron
	evSt, _ = nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "wh-s1",
		"project_key":        "org/wh-proj",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if evSt != http.StatusOK {
		t.Fatalf("event session.start failed: %d", evSt)
	}
	cronSt, _ := hub.Anon.Do(http.MethodPost, "/api/cote/test/run-cron", nil)
	if cronSt != http.StatusOK {
		t.Fatalf("run-cron failed: %d", cronSt)
	}

	mu.Lock()
	got := append([]receivedHook(nil), received...)
	mu.Unlock()

	var sawSlackNeedsYou, sawNtfyError, sawDiscordStale bool
	for _, h := range got {
		switch h.Path {
		case "/slack":
			if strings.Contains(h.Body, `"text"`) && strings.Contains(h.Body, "Need approval") {
				sawSlackNeedsYou = true
			}
		case "/ntfy":
			if strings.Contains(h.Title, "error") && strings.Contains(h.Body, "Build crashed") {
				sawNtfyError = true
			}
		case "/discord":
			if strings.Contains(h.Body, `"content"`) && strings.Contains(h.Body, "stale") {
				sawDiscordStale = true
			}
		}
	}
	if !sawSlackNeedsYou || !sawNtfyError || !sawDiscordStale {
		t.Fatalf("missing expected webhook deliveries: slack=%v ntfy=%v discord=%v (received=%+v)", sawSlackNeedsYou, sawNtfyError, sawDiscordStale, got)
	}

	// Verify last_status and last_sent_at updated on webhook record
	_, whRec := owner.Do(http.MethodGet, "/api/collections/alert_webhooks/records/"+whNtfy, nil)
	if whRec["last_status"] != "HTTP 200" || whRec["last_sent_at"] == "" {
		t.Fatalf("expected last_status='HTTP 200' and non-empty last_sent_at, got %v", whRec)
	}
	_ = whDiscord
}

func TestAuditLogsAndRetentionPruning(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{
		"COTE_TEST":           "1",
		"COTE_RETENTION_DAYS": "30",
	})
	owner := hub.NewUser(t)

	wsID := mustCreate(t, owner, "workspaces", map[string]any{"name": "AuditWS", "status_interval_min": 15})
	nodeClient, nodeID := hub.NewNode(t, wsID)

	// Trigger several audited actions: node.rename, message.send, session.end, project.archive
	owner.Do(http.MethodPost, "/api/cote/node/update", map[string]any{"node_id": nodeID, "label": "Audited-Node"})
	_, evBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "aud-s1",
		"project_key":        "org/aud-proj",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	sessID, _ := evBody["session_id"].(string)
	projID, _ := evBody["project_id"].(string)

	owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "super-secret-instruction-body",
	})
	owner.Do(http.MethodPost, "/api/cote/session/end", map[string]any{"session_id": sessID})
	owner.Do(http.MethodPost, "/api/cote/project/archive", map[string]any{"project_id": projID, "archived": true})

	// Check audit logs exist and do not leak message body
	st, auditResp := owner.Do(http.MethodGet, "/api/collections/audit_logs/records?perPage=100", nil)
	if st != http.StatusOK {
		t.Fatalf("list audit_logs failed: %d %v", st, auditResp)
	}
	items, _ := auditResp["items"].([]any)
	actions := map[string]bool{}
	for _, it := range items {
		m := it.(map[string]any)
		act, _ := m["action"].(string)
		det, _ := m["detail"].(string)
		actions[act] = true
		if strings.Contains(det, "super-secret-instruction-body") {
			t.Fatalf("audit log leaked message body: %v", m)
		}
	}
	for _, want := range []string{"node.rename", "message.send", "session.end", "project.archive"} {
		if !actions[want] {
			t.Fatalf("expected audit action %q, got actions=%v", want, actions)
		}
	}

	// Seed old (>30d) and recent (<30d) records for retention pruning
	oldDate := time.Now().UTC().Add(-60 * 24 * time.Hour).Format(time.RFC3339)
	recentDate := time.Now().UTC().Add(-2 * 24 * time.Hour).Format(time.RFC3339)

	oldEvID := mustCreate(t, hub.Super, "events", map[string]any{
		"session": sessID,
		"type":    "heartbeat",
		"payload": map[string]any{"old": true},
		"at":      oldDate,
	})
	newEvID := mustCreate(t, hub.Super, "events", map[string]any{
		"session": sessID,
		"type":    "heartbeat",
		"payload": map[string]any{"old": false},
		"at":      recentDate,
	})
	oldMsgID := mustCreate(t, hub.Super, "messages", map[string]any{
		"session": sessID,
		"kind":    "instruct",
		"body":    "old acked",
		"seq":     99,
		"status":  "acked",
		"origin":  "web",
		"expires": oldDate,
	})
	newMsgID := mustCreate(t, hub.Super, "messages", map[string]any{
		"session": sessID,
		"kind":    "instruct",
		"body":    "recent acked",
		"seq":     100,
		"status":  "acked",
		"origin":  "web",
		"expires": recentDate,
	})
	oldAuditID := mustCreate(t, hub.Super, "audit_logs", map[string]any{
		"action": "old.event",
		"actor":  "system",
		"target": "old",
		"detail": "old",
		"at":     oldDate,
	})

	cronSt, cronBody := hub.Anon.Do(http.MethodPost, "/api/cote/test/run-cron", nil)
	if cronSt != http.StatusOK {
		t.Fatalf("run-cron failed: %d %v", cronSt, cronBody)
	}

	// Old records must be pruned (404), recent records must remain (200)
	for _, gone := range []struct {
		col string
		id  string
	}{
		{"events", oldEvID},
		{"messages", oldMsgID},
		{"audit_logs", oldAuditID},
	} {
		gSt, _ := hub.Super.Do(http.MethodGet, "/api/collections/"+gone.col+"/records/"+gone.id, nil)
		if gSt != http.StatusNotFound {
			t.Fatalf("expected old %s/%s to be pruned (404), got %d", gone.col, gone.id, gSt)
		}
	}
	for _, kept := range []struct {
		col string
		id  string
	}{
		{"events", newEvID},
		{"messages", newMsgID},
	} {
		gSt, _ := hub.Super.Do(http.MethodGet, "/api/collections/"+kept.col+"/records/"+kept.id, nil)
		if gSt != http.StatusOK {
			t.Fatalf("expected recent %s/%s to be kept (200), got %d", kept.col, kept.id, gSt)
		}
	}
}
