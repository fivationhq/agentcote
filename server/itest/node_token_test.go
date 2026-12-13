package itest

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func doWithNodeToken(t *testing.T, baseURL, method, path, nodeToken string, body any) (int, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		t.Fatalf("new req: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if nodeToken != "" {
		req.Header.Set("X-Cote-Node-Token", nodeToken)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("http do: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return resp.StatusCode, out
}

func TestNodeTokenAuthRevokeAndVersion(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsAcme := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 12,
	})
	wsGlobex := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Globex",
		"status_interval_min": 5,
	})
	stdNode, _ := hub.NewNode(t, wsGlobex)

	// 1. Version route is public and returns 200
	vSt, vBody := hub.Anon.Do(http.MethodGet, "/api/cote/version", nil)
	if vSt != http.StatusOK || vBody["release_repo"] != "fivationhq/agentcote" {
		t.Fatalf("expected 200 version payload, got %d %v", vSt, vBody)
	}

	// 2. /api/cote/node/token is strictly owner-only
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/node/token", map[string]any{
		"machine": "cloud-1", "harness": "antigravity", "workspace_id": wsAcme,
	}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth node/token, got %d", st)
	}
	if st, _ := stdNode.Do(http.MethodPost, "/api/cote/node/token", map[string]any{
		"machine": "cloud-1", "harness": "antigravity", "workspace_id": wsAcme,
	}); st != http.StatusForbidden {
		t.Fatalf("expected 403 node calling node/token, got %d", st)
	}

	// 3. Owner creates a cloud node token for Acme
	tSt, tBody := owner.Do(http.MethodPost, "/api/cote/node/token", map[string]any{
		"machine":      "antigravity-cloud",
		"harness":      "antigravity",
		"workspace_id": wsAcme,
	})
	if tSt != http.StatusOK {
		t.Fatalf("create node token failed: %d %v", tSt, tBody)
	}
	rawToken, _ := tBody["token"].(string)
	nodeID, _ := tBody["node_id"].(string)
	if !strings.HasPrefix(rawToken, "cote_nt_") || len(rawToken) < 20 {
		t.Fatalf("expected cote_nt_ token, got %q", rawToken)
	}

	// 4. Token works on /api/cote/me and returns server-driven status_interval_min
	meSt, meBody := doWithNodeToken(t, hub.URL, http.MethodGet, "/api/cote/me", rawToken, nil)
	if meSt != http.StatusOK || meBody["node_id"] != nodeID || meBody["workspace_name"] != "Acme" || meBody["status_interval_min"] != float64(12) {
		t.Fatalf("unexpected /api/cote/me response: %d %v", meSt, meBody)
	}

	// 5. Token works on project, event (returns status_interval_min), lease, ack, archive
	pSt, _ := doWithNodeToken(t, hub.URL, http.MethodPost, "/api/cote/project", rawToken, map[string]any{
		"key":    "github.com/acme/demo-cloud",
		"title":  "Demo Cloud",
		"status": "Booted",
	})
	if pSt != http.StatusOK {
		t.Fatalf("project upsert with token failed: %d", pSt)
	}

	evSt, evBody := doWithNodeToken(t, hub.URL, http.MethodPost, "/api/cote/event", rawToken, map[string]any{
		"harness_session_id": "cloud-sess-1",
		"project_key":        "github.com/acme/demo-cloud",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if evSt != http.StatusOK || evBody["status_interval_min"] != float64(12) {
		t.Fatalf("event with token failed or missing interval: %d %v", evSt, evBody)
	}
	sessID, _ := evBody["session_id"].(string)

	// Queue an owner message and lease/ack using the node token
	mSt, mBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "Cloud hello",
	})
	if mSt != http.StatusOK {
		t.Fatalf("queue message failed: %d %v", mSt, mBody)
	}
	lSt, lBody := doWithNodeToken(t, hub.URL, http.MethodPost, "/api/cote/lease", rawToken, map[string]any{
		"harness_session_id": "cloud-sess-1",
		"project_key":        "github.com/acme/demo-cloud",
	})
	if lSt != http.StatusOK {
		t.Fatalf("lease with token failed: %d %v", lSt, lBody)
	}
	msgs, _ := lBody["messages"].([]any)
	if len(msgs) != 1 {
		t.Fatalf("expected 1 leased msg, got %d", len(msgs))
	}
	leaseGen, _ := lBody["lease_gen"].(string)
	ackSt, _ := doWithNodeToken(t, hub.URL, http.MethodPost, "/api/cote/ack", rawToken, map[string]any{
		"message_ids": []string{msgs[0].(map[string]any)["id"].(string)},
		"lease_gen":   leaseGen,
	})
	if ackSt != http.StatusOK {
		t.Fatalf("ack with token failed: %d", ackSt)
	}

	// Archive works with node token
	aSt, aBody := doWithNodeToken(t, hub.URL, http.MethodPost, "/api/cote/project/archive", rawToken, map[string]any{
		"key": "github.com/acme/demo-cloud",
	})
	if aSt != http.StatusOK || aBody["found"] != true || aBody["archived"] != true {
		t.Fatalf("archive with token failed: %d %v", aSt, aBody)
	}

	// 6. Revoking the node immediately rejects the token (401)
	rSt, _ := owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": nodeID})
	if rSt != http.StatusOK {
		t.Fatalf("revoke failed: %d", rSt)
	}
	if st, _ := doWithNodeToken(t, hub.URL, http.MethodGet, "/api/cote/me", rawToken, nil); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 after revoking node token, got %d", st)
	}
}
