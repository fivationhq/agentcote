package itest

import (
	"net/http"
	"testing"
)

func TestHubStatusRequiresOwner(t *testing.T) {
	hub := startHub(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	anonStatus, anonBody := hub.Anon.Do(http.MethodGet, "/api/cote/status", nil)
	if anonStatus != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon GET /api/cote/status, got %d %v", anonStatus, anonBody)
	}

	nodeStatus, nodeBody := nodeClient.Do(http.MethodGet, "/api/cote/status", nil)
	if nodeStatus != http.StatusForbidden {
		t.Fatalf("expected 403 for node GET /api/cote/status, got %d %v", nodeStatus, nodeBody)
	}
}

func TestHubStatusProgressesFromEmptyToReady(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	// 1. Fresh hub: ready == false, counts 0, workspaces/nodes/projects checks ok == false
	st1, b1 := owner.Do(http.MethodGet, "/api/cote/status", nil)
	if st1 != http.StatusOK {
		t.Fatalf("expected 200 from /api/cote/status, got %d %v", st1, b1)
	}
	if ready, _ := b1["ready"].(bool); ready {
		t.Fatalf("expected ready=false on fresh hub, got true (%v)", b1)
	}
	if b1["mfa_mode"] != "mfa_otp" {
		t.Fatalf("expected mfa_mode=mfa_otp, got %v", b1["mfa_mode"])
	}
	if smtpCfg, _ := b1["smtp_configured"].(bool); !smtpCfg {
		t.Fatalf("expected smtp_configured=true, got %v", b1["smtp_configured"])
	}

	counts1, _ := b1["counts"].(map[string]any)
	if counts1["workspaces"] != float64(0) || counts1["active_nodes"] != float64(0) || counts1["projects"] != float64(0) {
		t.Fatalf("expected zero counts on fresh hub, got %v", counts1)
	}

	checks1 := indexChecks(t, b1)
	for _, id := range []string{"workspaces", "nodes", "projects"} {
		chk, ok := checks1[id]
		if !ok {
			t.Fatalf("missing check %q in %v", id, b1["checks"])
		}
		if okVal, _ := chk["ok"].(bool); okVal {
			t.Fatalf("expected check %q ok=false on fresh hub, got %v", id, chk)
		}
	}

	// 2. Create workspace Personal, create antigravity node, upsert project, emit session.start
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Personal",
		"color":               "#16a34a",
		"status_interval_min": 30,
	})

	nodeEmail := "node-agy@example.com"
	nodePass := "NodeSecretPass1234567890!"
	mustCreate(t, hub.Super, "nodes", map[string]any{
		"email":           nodeEmail,
		"password":        nodePass,
		"passwordConfirm": nodePass,
		"machine":         "demo-mac",
		"harness":         "antigravity",
		"workspace":       wsID,
		"revoked":         false,
		"verified":        true,
	})
	authSt, authBody := hub.Anon.Do(http.MethodPost, "/api/collections/nodes/auth-with-password", map[string]any{
		"identity": nodeEmail,
		"password": nodePass,
	})
	if authSt != http.StatusOK {
		t.Fatalf("node auth failed: %d %v", authSt, authBody)
	}
	nodeClient := newClient(hub.URL, authBody["token"].(string))

	pSt, pBody := nodeClient.Do(http.MethodPost, "/api/cote/project", map[string]any{
		"key":    "github.com/personal/demo-ready",
		"title":  "Demo Ready",
		"goal":   "Verify readiness",
		"status": "Running",
	})
	if pSt != http.StatusOK {
		t.Fatalf("/api/cote/project failed: %d %v", pSt, pBody)
	}

	eSt, eBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "agy-ready-1",
		"project_key":        "github.com/personal/demo-ready",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if eSt != http.StatusOK {
		t.Fatalf("/api/cote/event failed: %d %v", eSt, eBody)
	}

	// 3. Re-check GET /api/cote/status -> ready == true
	st2, b2 := owner.Do(http.MethodGet, "/api/cote/status", nil)
	if st2 != http.StatusOK {
		t.Fatalf("expected 200 from /api/cote/status, got %d %v", st2, b2)
	}
	if ready, _ := b2["ready"].(bool); !ready {
		t.Fatalf("expected ready=true after setup, got false (%v)", b2)
	}

	counts2, _ := b2["counts"].(map[string]any)
	if counts2["workspaces"] != float64(1) || counts2["active_nodes"] != float64(1) || counts2["projects"] != float64(1) || counts2["active_sessions"] != float64(1) {
		t.Fatalf("unexpected counts after setup: %v", counts2)
	}

	harnesses, _ := b2["harnesses_enrolled"].([]any)
	foundAgy := false
	for _, h := range harnesses {
		if h == "antigravity" {
			foundAgy = true
		}
	}
	if !foundAgy {
		t.Fatalf("expected harnesses_enrolled to contain antigravity, got %v", harnesses)
	}

	checks2 := indexChecks(t, b2)
	for id, chk := range checks2 {
		req, _ := chk["required"].(bool)
		okVal, _ := chk["ok"].(bool)
		if req && !okVal {
			t.Fatalf("required check %q is not ok after setup: %v", id, chk)
		}
	}
}

func indexChecks(t *testing.T, body map[string]any) map[string]map[string]any {
	t.Helper()
	raw, ok := body["checks"].([]any)
	if !ok {
		t.Fatalf("expected checks array, got %T (%v)", body["checks"], body["checks"])
	}
	out := make(map[string]map[string]any, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if id, _ := m["id"].(string); id != "" {
			out[id] = m
		}
	}
	return out
}
