package itest

import (
	"net/http"
	"testing"
	"time"
)

func TestEnrollHappyPath(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 30,
	})
	wsPersonalID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Personal",
		"color":               "#16a34a",
		"status_interval_min": 30,
	})
	projAcmeID := mustCreate(t, hub.Super, "projects", map[string]any{
		"workspace": wsAcmeID,
		"key":       "demo-acme",
		"title":     "Demo Acme",
		"env":       "dev",
	})
	projPersID := mustCreate(t, hub.Super, "projects", map[string]any{
		"workspace": wsPersonalID,
		"key":       "demo-personal",
		"title":     "Demo Personal",
		"env":       "dev",
	})

	// 1. Start enrollment
	sStatus, sBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-laptop",
		"harness": "claude-code",
	})
	if sStatus != http.StatusOK {
		t.Fatalf("enroll/start failed: status=%d body=%v", sStatus, sBody)
	}
	enrollID, _ := sBody["enroll_id"].(string)
	code, _ := sBody["code"].(string)
	pollSecret, _ := sBody["poll_secret"].(string)
	if enrollID == "" || len(code) != 8 || pollSecret == "" {
		t.Fatalf("unexpected enroll/start response: %v", sBody)
	}

	// Poll while pending
	pStatus0, pBody0 := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": pollSecret,
	})
	if pStatus0 != http.StatusOK || pBody0["status"] != "pending" {
		t.Fatalf("expected 200 pending on initial poll, got %d %v", pStatus0, pBody0)
	}

	// 2. Approve with hyphenated lowercase code (XXXX-XXXX) and both workspaces
	hyphenatedCode := code[:4] + "-" + code[4:]
	aStatus, aBody := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          hyphenatedCode,
		"workspace_ids": []string{wsAcmeID, wsPersonalID},
	})
	if aStatus != http.StatusOK {
		t.Fatalf("enroll/approve failed: status=%d body=%v", aStatus, aBody)
	}

	// 3. Poll returns 2 credentials
	pStatus, pBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": pollSecret,
	})
	if pStatus != http.StatusOK || pBody["status"] != "approved" {
		t.Fatalf("expected 200 approved on poll, got %d %v", pStatus, pBody)
	}
	rawCreds, _ := pBody["credentials"].([]any)
	if len(rawCreds) != 2 {
		t.Fatalf("expected 2 credentials, got %d (%v)", len(rawCreds), pBody)
	}

	// 4. Each credential authenticates as a node and sees only its own workspace's projects
	seenWorkspaces := map[string]bool{}
	for _, rc := range rawCreds {
		cred, _ := rc.(map[string]any)
		wsID, _ := cred["workspace_id"].(string)
		wsName, _ := cred["workspace_name"].(string)
		nodeID, _ := cred["node_id"].(string)
		identity, _ := cred["identity"].(string)
		password, _ := cred["password"].(string)
		if wsID == "" || wsName == "" || nodeID == "" || identity == "" || len(password) < 32 {
			t.Fatalf("incomplete credential fields: %v", cred)
		}
		seenWorkspaces[wsName] = true

		authStatus, authBody := hub.Anon.Do(http.MethodPost, "/api/collections/nodes/auth-with-password", map[string]any{
			"identity": identity,
			"password": password,
		})
		if authStatus != http.StatusOK {
			t.Fatalf("enrolled node auth failed for %s: %d %v", wsName, authStatus, authBody)
		}
		tok, _ := authBody["token"].(string)
		nodeClient := newClient(hub.URL, tok)

		// Verify /api/cote/me
		meStatus, meBody := nodeClient.Do(http.MethodGet, "/api/cote/me", nil)
		if meStatus != http.StatusOK || meBody["node_id"] != nodeID || meBody["workspace"] != wsID {
			t.Fatalf("/api/cote/me mismatch for %s: %d %v", wsName, meStatus, meBody)
		}

		// Verify workspace scoping on projects
		lStatus, lBody := nodeClient.Do(http.MethodGet, "/api/collections/projects/records", nil)
		if lStatus != http.StatusOK {
			t.Fatalf("node list projects failed: %d %v", lStatus, lBody)
		}
		ids := itemIDs(t, lBody)
		if wsID == wsAcmeID {
			if !containsID(ids, projAcmeID) || containsID(ids, projPersID) {
				t.Fatalf("Acme node saw wrong projects: %v", ids)
			}
		} else {
			if !containsID(ids, projPersID) || containsID(ids, projAcmeID) {
				t.Fatalf("Personal node saw wrong projects: %v", ids)
			}
		}
	}
	if !seenWorkspaces["Acme"] || !seenWorkspaces["Personal"] {
		t.Fatalf("expected credentials for Acme and Personal, got %v", seenWorkspaces)
	}
}

func TestEnrollCredentialsOnlyOnce(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})

	_, sBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-box",
		"harness": "claude-code",
	})
	enrollID, _ := sBody["enroll_id"].(string)
	code, _ := sBody["code"].(string)
	pollSecret, _ := sBody["poll_secret"].(string)

	aStatus, aBody := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          code,
		"workspace_ids": []string{wsID},
	})
	if aStatus != http.StatusOK {
		t.Fatalf("approve failed: %d %v", aStatus, aBody)
	}

	// First poll -> 200 with credentials
	p1Status, p1Body := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": pollSecret,
	})
	if p1Status != http.StatusOK || p1Body["status"] != "approved" {
		t.Fatalf("first poll expected 200 approved, got %d %v", p1Status, p1Body)
	}

	// Second poll -> 410 Gone
	p2Status, p2Body := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": pollSecret,
	})
	if p2Status != http.StatusGone {
		t.Fatalf("second poll expected 410 Gone, got %d %v", p2Status, p2Body)
	}

	// Superuser verifies enrollments.credentials is empty/null and status == collected
	gStatus, gBody := hub.Super.Do(http.MethodGet, "/api/collections/enrollments/records/"+enrollID, nil)
	if gStatus != http.StatusOK {
		t.Fatalf("super get enrollment failed: %d %v", gStatus, gBody)
	}
	if gBody["status"] != "collected" {
		t.Fatalf("expected status=collected, got %v", gBody["status"])
	}
	if creds := gBody["credentials"]; creds != nil {
		if arr, ok := creds.([]any); !ok || len(arr) != 0 {
			t.Fatalf("expected enrollments.credentials to be nil/empty after collection, got %#v", creds)
		}
	}
}

func TestEnrollExpired(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{
		"COTE_ENROLL_TTL_SEC": "1",
	})
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})

	sStatus, sBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-exp",
		"harness": "claude-code",
	})
	if sStatus != http.StatusOK {
		t.Fatalf("enroll/start failed: %d %v", sStatus, sBody)
	}
	enrollID, _ := sBody["enroll_id"].(string)
	code, _ := sBody["code"].(string)
	pollSecret, _ := sBody["poll_secret"].(string)

	time.Sleep(1500 * time.Millisecond)

	// Approve after expiry -> 410
	aStatus, aBody := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          code,
		"workspace_ids": []string{wsID},
	})
	if aStatus != http.StatusGone {
		t.Fatalf("expected 410 Gone on expired approve, got %d %v", aStatus, aBody)
	}

	// Poll after expiry -> 410
	pStatus, pBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": pollSecret,
	})
	if pStatus != http.StatusGone {
		t.Fatalf("expected 410 Gone on expired poll, got %d %v", pStatus, pBody)
	}
}

func TestEnrollWrongPollSecret(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})

	_, sBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-wrong-secret",
		"harness": "claude-code",
	})
	enrollID, _ := sBody["enroll_id"].(string)
	code, _ := sBody["code"].(string)

	aStatus, _ := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          code,
		"workspace_ids": []string{wsID},
	})
	if aStatus != http.StatusOK {
		t.Fatalf("approve failed: %d", aStatus)
	}

	pStatus, pBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": "wrong-secret-value-0000000000000000000000000000",
	})
	if pStatus != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong poll_secret, got %d %v", pStatus, pBody)
	}
	if _, hasCreds := pBody["credentials"]; hasCreds {
		t.Fatalf("wrong poll_secret must not return credentials: %v", pBody)
	}
}

func TestEnrollApproveRequiresOwner(t *testing.T) {
	hub := startHub(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	_, sBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-authz",
		"harness": "claude-code",
	})
	code, _ := sBody["code"].(string)

	// Anon approve -> 401
	anonStatus, anonBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          code,
		"workspace_ids": []string{wsID},
	})
	if anonStatus != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon approve, got %d %v", anonStatus, anonBody)
	}

	// Node approve -> 403
	nodeStatus, nodeBody := nodeClient.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          code,
		"workspace_ids": []string{wsID},
	})
	if nodeStatus != http.StatusForbidden {
		t.Fatalf("expected 403 for node approve, got %d %v", nodeStatus, nodeBody)
	}
}

func TestEnrollLocksAfterFiveBadCodes(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})

	sStatus, sBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-lock",
		"harness": "claude-code",
	})
	if sStatus != http.StatusOK {
		t.Fatalf("enroll/start failed: %d %v", sStatus, sBody)
	}
	enrollID, _ := sBody["enroll_id"].(string)
	realCode, _ := sBody["code"].(string)

	for i := 0; i < 5; i++ {
		badStatus, _ := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
			"code":          "ZZZZZZZZ",
			"workspace_ids": []string{wsID},
		})
		if badStatus != http.StatusForbidden {
			t.Fatalf("attempt %d: expected 403 for bad code, got %d", i+1, badStatus)
		}
	}

	// Verify status is now locked
	gStatus, gBody := hub.Super.Do(http.MethodGet, "/api/collections/enrollments/records/"+enrollID, nil)
	if gStatus != http.StatusOK || gBody["status"] != "locked" {
		t.Fatalf("expected enrollment status=locked after 5 bad codes, got %d %v", gStatus, gBody)
	}

	// 6th approve with the REAL code must be rejected
	realStatus, realBody := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":          realCode,
		"workspace_ids": []string{wsID},
	})
	if realStatus >= 200 && realStatus < 300 {
		t.Fatalf("expected locked enrollment to reject real code, got %d %v", realStatus, realBody)
	}
}

func TestRevokedNodeRejected(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	projID := mustCreate(t, hub.Super, "projects", map[string]any{
		"workspace": wsID,
		"key":       "demo-rev",
		"title":     "Demo Rev",
		"env":       "dev",
	})

	nodeClient, nodeID := hub.NewNode(t, wsID)

	// Fetch node email for re-auth check later
	_, nodeRec := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	nodeEmail, _ := nodeRec["email"].(string)

	// Before revoke: /api/cote/me -> 200
	meBefore, meBodyBefore := nodeClient.Do(http.MethodGet, "/api/cote/me", nil)
	if meBefore != http.StatusOK {
		t.Fatalf("expected 200 from /api/cote/me before revoke, got %d %v", meBefore, meBodyBefore)
	}

	// Anon and node cannot revoke
	anonRev, _ := hub.Anon.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": nodeID})
	if anonRev != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon revoke, got %d", anonRev)
	}
	nodeRev, _ := nodeClient.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": nodeID})
	if nodeRev != http.StatusForbidden {
		t.Fatalf("expected 403 for node revoke, got %d", nodeRev)
	}

	// Owner revokes node -> 200
	revStatus, revBody := owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{
		"node_id": nodeID,
	})
	if revStatus != http.StatusOK {
		t.Fatalf("owner revoke failed: %d %v", revStatus, revBody)
	}

	// With the EXACT SAME pre-revocation JWT:
	// 1) GET /api/cote/me -> 401
	meAfter, meBodyAfter := nodeClient.Do(http.MethodGet, "/api/cote/me", nil)
	if meAfter != http.StatusUnauthorized {
		t.Fatalf("expected 401 from /api/cote/me after revoke, got %d %v", meAfter, meBodyAfter)
	}

	// 2) POST /api/collections/nodes/auth-refresh -> 401
	refStatus, refBody := nodeClient.Do(http.MethodPost, "/api/collections/nodes/auth-refresh", nil)
	if refStatus != http.StatusUnauthorized {
		t.Fatalf("expected 401 from auth-refresh after revoke, got %d %v", refStatus, refBody)
	}

	// 3) GET /api/collections/projects/records -> no access (401/403 or 0 items) and view -> 403/404
	pListStatus, pListBody := nodeClient.Do(http.MethodGet, "/api/collections/projects/records", nil)
	if pListStatus == http.StatusOK && len(itemIDs(t, pListBody)) > 0 {
		t.Fatalf("revoked pre-existing JWT must not list projects, got %v", pListBody)
	}
	pViewStatus, pViewBody := nodeClient.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil)
	if pViewStatus >= 200 && pViewStatus < 300 {
		t.Fatalf("revoked pre-existing JWT must not view project, got %d %v", pViewStatus, pViewBody)
	}

	// 4) Re-auth with old password fails (400)
	reAuthStatus, reAuthBody := hub.Anon.Do(http.MethodPost, "/api/collections/nodes/auth-with-password", map[string]any{
		"identity": nodeEmail,
		"password": "NodeSecretPass1234567890!",
	})
	if reAuthStatus != http.StatusBadRequest && reAuthStatus != http.StatusForbidden {
		t.Fatalf("expected 400/403 on re-auth with old password after revoke, got %d %v", reAuthStatus, reAuthBody)
	}
}

func TestEnrollApproveCreatesRequestedWorkspaces(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	personalID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Personal",
		"color":               "#16a34a",
		"status_interval_min": 30,
	})
	existingNode, _ := hub.NewNode(t, personalID)

	// 1. Start enrollment 1
	sStatus, sBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-workstation",
		"harness": "claude-code",
	})
	if sStatus != http.StatusOK {
		t.Fatalf("enroll/start failed: %d %v", sStatus, sBody)
	}
	enrollID, _ := sBody["enroll_id"].(string)
	code, _ := sBody["code"].(string)
	pollSecret, _ := sBody["poll_secret"].(string)

	// Anon (401) and node (403) cannot use create_workspaces
	anonSt, _ := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":              code,
		"create_workspaces": []string{"Acme"},
	})
	if anonSt != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon approve with create_workspaces, got %d", anonSt)
	}
	nodeSt, _ := existingNode.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":              code,
		"create_workspaces": []string{"Acme"},
	})
	if nodeSt != http.StatusForbidden {
		t.Fatalf("expected 403 for node approve with create_workspaces, got %d", nodeSt)
	}

	// 2. Owner approves with workspace_ids=[personalID] + create_workspaces=["Acme", "Globex", "Personal", ""]
	aStatus, aBody := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":              code,
		"workspace_ids":     []string{personalID},
		"create_workspaces": []string{"Acme", "Globex", "Personal", ""},
	})
	if aStatus != http.StatusOK {
		t.Fatalf("enroll/approve failed: %d %v", aStatus, aBody)
	}

	// Verify exactly 3 workspaces exist (Personal reused, Acme & Globex created)
	_, wsList := hub.Super.Do(http.MethodGet, "/api/collections/workspaces/records", nil)
	wsItems, _ := wsList["items"].([]any)
	if len(wsItems) != 3 {
		t.Fatalf("expected 3 total workspaces (Personal, Acme, Globex), got %d (%v)", len(wsItems), wsList)
	}

	// 3. Poll returns 3 credentials (Personal, Acme, Globex), each authenticating into its own workspace
	pStatus, pBody := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID,
		"poll_secret": pollSecret,
	})
	if pStatus != http.StatusOK || pBody["status"] != "approved" {
		t.Fatalf("expected 200 approved on poll, got %d %v", pStatus, pBody)
	}
	rawCreds, _ := pBody["credentials"].([]any)
	if len(rawCreds) != 3 {
		t.Fatalf("expected 3 credentials, got %d (%v)", len(rawCreds), pBody)
	}

	seenWS := map[string]bool{}
	for _, rc := range rawCreds {
		cred, _ := rc.(map[string]any)
		wsID, _ := cred["workspace_id"].(string)
		wsName, _ := cred["workspace_name"].(string)
		identity, _ := cred["identity"].(string)
		password, _ := cred["password"].(string)
		seenWS[wsName] = true

		authSt, authBody := hub.Anon.Do(http.MethodPost, "/api/collections/nodes/auth-with-password", map[string]any{
			"identity": identity,
			"password": password,
		})
		if authSt != http.StatusOK {
			t.Fatalf("node auth failed for %s: %d %v", wsName, authSt, authBody)
		}
		nc := newClient(hub.URL, authBody["token"].(string))
		meSt, meBody := nc.Do(http.MethodGet, "/api/cote/me", nil)
		if meSt != http.StatusOK || meBody["workspace"] != wsID {
			t.Fatalf("/api/cote/me mismatch for %s: %d %v", wsName, meSt, meBody)
		}
	}
	if !seenWS["Personal"] || !seenWS["Acme"] || !seenWS["Globex"] {
		t.Fatalf("expected Personal, Acme, Globex credentials, got %v", seenWS)
	}

	// 4. Approving with ONLY create_workspaces (empty workspace_ids) works cleanly
	_, sBody2 := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/start", map[string]any{
		"machine": "demo-laptop-2",
		"harness": "antigravity",
	})
	enrollID2, _ := sBody2["enroll_id"].(string)
	code2, _ := sBody2["code"].(string)
	pollSecret2, _ := sBody2["poll_secret"].(string)

	a2St, a2Body := owner.Do(http.MethodPost, "/api/cote/enroll/approve", map[string]any{
		"code":              code2,
		"workspace_ids":     []string{},
		"create_workspaces": []string{"Initech"},
	})
	if a2St != http.StatusOK {
		t.Fatalf("approve with only create_workspaces failed: %d %v", a2St, a2Body)
	}

	p2St, p2Body := hub.Anon.Do(http.MethodPost, "/api/cote/enroll/poll", map[string]any{
		"enroll_id":   enrollID2,
		"poll_secret": pollSecret2,
	})
	if p2St != http.StatusOK || p2Body["status"] != "approved" {
		t.Fatalf("poll 2 expected 200 approved, got %d %v", p2St, p2Body)
	}
	rawCreds2, _ := p2Body["credentials"].([]any)
	if len(rawCreds2) != 1 {
		t.Fatalf("expected 1 credential for Initech, got %d (%v)", len(rawCreds2), p2Body)
	}
	c0, _ := rawCreds2[0].(map[string]any)
	if c0["workspace_name"] != "Initech" {
		t.Fatalf("expected workspace_name=Initech, got %v", c0["workspace_name"])
	}
}
