package itest

import (
	"fmt"
	"net/http"
	"testing"
)

type seededFixture struct {
	wsAcmeID     string
	wsPersonalID string
	nodeA1       *Client
	nodeA1ID     string
	nodeA2       *Client
	nodeA2ID     string
	nodeB1       *Client
	nodeB1ID     string
	nodeRevoked  *Client
	nodeRevID    string
	projAcmeID   string
	projPersID   string
	sessA1ID     string
	sessA2ID     string
	sessB1ID     string
	eventA1ID    string
	eventA2ID    string
	reqA1ID      string
	reqA2ID      string
	msgA1ID      string
	enrollID     string
	setupTokID   string
	totpSecID    string
	signingKeyID string
	webhookID     string
	auditLogID    string
	roomID        string
	roomMemberID  string
	roomCursorID  string
	roomMessageID string
	memoryID      string
	claimID       string
	nodeResID     string
}

func mustCreate(t *testing.T, c *Client, col string, body map[string]any) string {
	t.Helper()
	status, res := c.Do(http.MethodPost, "/api/collections/"+col+"/records", body)
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("seed %s failed: status=%d body=%v", col, status, res)
	}
	id, _ := res["id"].(string)
	if id == "" {
		t.Fatalf("seed %s returned empty id: %v", col, res)
	}
	return id
}

func seedRulesFixture(t *testing.T, hub *Hub) *seededFixture {
	t.Helper()
	f := &seededFixture{}

	f.wsAcmeID = mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 30,
	})
	f.wsPersonalID = mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Personal",
		"color":               "#16a34a",
		"status_interval_min": 30,
	})

	f.nodeA1, f.nodeA1ID = hub.NewNode(t, f.wsAcmeID)
	f.nodeA2, f.nodeA2ID = hub.NewNode(t, f.wsAcmeID)
	f.nodeB1, f.nodeB1ID = hub.NewNode(t, f.wsPersonalID)

	// Create a node, obtain a valid token, then revoke it via superuser.
	f.nodeRevoked, f.nodeRevID = hub.NewNode(t, f.wsAcmeID)
	status, body := hub.Super.Do(http.MethodPatch, "/api/collections/nodes/records/"+f.nodeRevID, map[string]any{
		"revoked": true,
	})
	if status != http.StatusOK {
		t.Fatalf("revoke node failed: status=%d body=%v", status, body)
	}

	f.projAcmeID = mustCreate(t, hub.Super, "projects", map[string]any{
		"workspace": f.wsAcmeID,
		"key":       "demo-acme-api",
		"title":     "Demo Acme API",
		"env":       "dev",
	})
	f.projPersID = mustCreate(t, hub.Super, "projects", map[string]any{
		"workspace": f.wsPersonalID,
		"key":       "demo-personal-notes",
		"title":     "Demo Personal Notes",
		"env":       "dev",
	})

	f.sessA1ID = mustCreate(t, hub.Super, "sessions", map[string]any{
		"node":               f.nodeA1ID,
		"project":            f.projAcmeID,
		"harness_session_id": "sess-a1-1",
		"state":              "working",
	})
	f.sessA2ID = mustCreate(t, hub.Super, "sessions", map[string]any{
		"node":               f.nodeA2ID,
		"project":            f.projAcmeID,
		"harness_session_id": "sess-a2-1",
		"state":              "working",
	})
	f.sessB1ID = mustCreate(t, hub.Super, "sessions", map[string]any{
		"node":               f.nodeB1ID,
		"project":            f.projPersID,
		"harness_session_id": "sess-b1-1",
		"state":              "idle",
	})

	f.eventA1ID = mustCreate(t, hub.Super, "events", map[string]any{
		"session": f.sessA1ID,
		"type":    "status",
		"payload": map[string]any{"text": "working on demo-acme-api"},
	})
	f.eventA2ID = mustCreate(t, hub.Super, "events", map[string]any{
		"session": f.sessA2ID,
		"type":    "status",
		"payload": map[string]any{"text": "working on other session"},
	})

	f.reqA1ID = mustCreate(t, hub.Super, "requests", map[string]any{
		"session": f.sessA1ID,
		"kind":    "question",
		"summary": "Proceed with migration?",
		"status":  "open",
	})
	f.reqA2ID = mustCreate(t, hub.Super, "requests", map[string]any{
		"session": f.sessA2ID,
		"kind":    "permission",
		"summary": "Run tests?",
		"status":  "open",
	})
	f.msgA1ID = mustCreate(t, hub.Super, "messages", map[string]any{
		"session": f.sessA1ID,
		"kind":    "instruct",
		"body":    "Demo instruction",
		"seq":     1,
		"status":  "queued",
		"origin":  "web",
	})

	f.enrollID = mustCreate(t, hub.Super, "enrollments", map[string]any{
		"code_hash":        "hash-code-1",
		"poll_secret_hash": "hash-poll-1",
		"machine":          "demo-laptop",
		"harness":          "claude-code",
		"status":           "pending",
		"credentials":      map[string]any{"secret": "do-not-expose"},
	})

	f.setupTokID = mustCreate(t, hub.Super, "setup_tokens", map[string]any{
		"token_hash": "hash-setup-1",
		"used":       false,
	})

	f.webhookID = mustCreate(t, hub.Super, "alert_webhooks", map[string]any{
		"name":      "Ops Slack",
		"workspace": f.wsAcmeID,
		"kind":      "slack",
		"url":       "https://hooks.example.com/services/T0/B0/XXXX",
		"events":    []string{"needs_you", "error"},
		"enabled":   true,
	})

	f.auditLogID = mustCreate(t, hub.Super, "audit_logs", map[string]any{
		"action": "node.enroll",
		"actor":  "owner@example.com",
		"target": f.nodeA1ID,
		"detail": "enrolled node",
	})

	f.roomID = mustCreate(t, hub.Super, "rooms", map[string]any{
		"workspace":   f.wsAcmeID,
		"kind":        "general",
		"name":        "general",
		"policy":      "moderated",
		"last_seq":    1,
		"turn_budget": 15,
		"turns_used":  0,
		"archived":    false,
	})
	f.roomMemberID = mustCreate(t, hub.Super, "room_members", map[string]any{
		"room":    f.roomID,
		"project": f.projAcmeID,
		"harness": "claude-code",
		"member_kind": "project",
	})
	f.roomCursorID = mustCreate(t, hub.Super, "room_cursors", map[string]any{
		"room":          f.roomID,
		"node":          f.nodeA1ID,
		"project":       f.projAcmeID,
		"last_read_seq": 0,
	})
	f.roomMessageID = mustCreate(t, hub.Super, "room_messages", map[string]any{
		"room":         f.roomID,
		"seq":          1,
		"sender_type":  "owner",
		"sender_label": "Owner",
		"kind":         "note",
		"body":         "Welcome to #general",
		"status":       "published",
		"at":           "2026-12-15 08:00:00.000Z",
	})
	f.memoryID = mustCreate(t, hub.Super, "workspace_memory", map[string]any{
		"workspace": f.wsAcmeID,
		"key":       "git-signoff",
		"category":  "rule",
		"body":      "Always commit with -s",
		"verified":  false,
		"status":    "published",
	})
	f.claimID = mustCreate(t, hub.Super, "claims", map[string]any{
		"workspace":    f.wsAcmeID,
		"project":      f.projAcmeID,
		"session":      f.sessA1ID,
		"resource":     "branch:main",
		"note":         "updating docs",
		"holder_label": "claude-code@mbp",
		"expires_at":   "2027-01-01 00:00:00.000Z",
	})
	f.nodeResID = mustCreate(t, hub.Super, "node_resources", map[string]any{
		"node":             f.nodeA1ID,
		"workspace":        f.wsAcmeID,
		"share_with_peers": false,
		"hardware":         map[string]any{"cpus": 8},
	})

	return f
}

func itemIDs(t *testing.T, body map[string]any) []string {
	t.Helper()
	raw, ok := body["items"].([]any)
	if !ok {
		return nil
	}
	ids := make([]string, 0, len(raw))
	for _, it := range raw {
		if m, ok := it.(map[string]any); ok {
			if id, ok := m["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func containsID(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func TestPublicSignupBlocked(t *testing.T) {
	hub := startHub(t)

	status, body := hub.Anon.Do(http.MethodPost, "/api/collections/users/records", map[string]any{
		"email":           "intruder@example.com",
		"password":        "IntruderPass123!",
		"passwordConfirm": "IntruderPass123!",
		"name":            "Intruder",
	})
	if status != http.StatusBadRequest && status != http.StatusForbidden {
		t.Fatalf("expected 400 or 403 for anonymous user signup, got %d (body=%v)", status, body)
	}
}

func TestNodeCannotCreateAnything(t *testing.T) {
	hub := startHub(t)
	f := seedRulesFixture(t, hub)

	attempts := []struct {
		col  string
		body map[string]any
	}{
		{"workspaces", map[string]any{"name": "Globex", "status_interval_min": 30}},
		{"projects", map[string]any{"workspace": f.wsAcmeID, "key": "demo-unauth", "title": "Unauth", "env": "dev"}},
		{"sessions", map[string]any{"node": f.nodeA1ID, "project": f.projAcmeID, "harness_session_id": "unauth-1", "state": "working"}},
		{"events", map[string]any{"session": f.sessA1ID, "type": "status", "payload": map[string]any{"text": "hi"}}},
		{"requests", map[string]any{"session": f.sessA1ID, "kind": "question", "summary": "q", "status": "open"}},
		{"nodes", map[string]any{"email": "rogue-node@example.com", "password": "Password12345!", "passwordConfirm": "Password12345!", "machine": "demo-rogue", "harness": "claude-code", "workspace": f.wsAcmeID}},
		{"enrollments", map[string]any{"code_hash": "x", "poll_secret_hash": "y", "machine": "m", "harness": "claude-code", "status": "pending"}},
		{"setup_tokens", map[string]any{"token_hash": "x", "used": false}},
		{"alert_webhooks", map[string]any{"name": "Rogue", "kind": "generic", "url": "https://evil.example.com/hook", "enabled": true}},
		{"audit_logs", map[string]any{"action": "fake.action", "actor": "node", "target": "x", "detail": "y"}},
	}

	for _, a := range attempts {
		status, body := f.nodeA1.Do(http.MethodPost, "/api/collections/"+a.col+"/records", a.body)
		if status >= 200 && status < 300 {
			t.Errorf("node should NOT be able to create in %s, got %d (body=%v)", a.col, status, body)
		}
	}
}

func TestNodeCannotUpdateSelf(t *testing.T) {
	hub := startHub(t)
	f := seedRulesFixture(t, hub)

	status, body := f.nodeA1.Do(http.MethodPatch, "/api/collections/nodes/records/"+f.nodeA1ID, map[string]any{
		"workspace": f.wsPersonalID,
		"revoked":   false,
	})
	if status >= 200 && status < 300 {
		t.Fatalf("node should NOT be able to update self, got %d (body=%v)", status, body)
	}

	// Verify workspace is unchanged.
	gStatus, gBody := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+f.nodeA1ID, nil)
	if gStatus != http.StatusOK {
		t.Fatalf("super get node failed: %d %v", gStatus, gBody)
	}
	if gBody["workspace"] != f.wsAcmeID {
		t.Fatalf("node workspace changed unexpectedly: got %v, want %s", gBody["workspace"], f.wsAcmeID)
	}
}

func TestNodeSeesOnlyOwnWorkspace(t *testing.T) {
	hub := startHub(t)
	f := seedRulesFixture(t, hub)

	status, body := f.nodeA1.Do(http.MethodGet, "/api/collections/projects/records", nil)
	if status != http.StatusOK {
		t.Fatalf("node list projects failed: %d %v", status, body)
	}
	ids := itemIDs(t, body)
	if !containsID(ids, f.projAcmeID) {
		t.Fatalf("expected Acme project %s in nodeA1 list, got %v", f.projAcmeID, ids)
	}
	if containsID(ids, f.projPersID) {
		t.Fatalf("Personal project %s leaked into nodeA1 list: %v", f.projPersID, ids)
	}
}

func TestNodeSeesOnlyOwnSessions(t *testing.T) {
	hub := startHub(t)
	f := seedRulesFixture(t, hub)

	status, body := f.nodeA1.Do(http.MethodGet, "/api/collections/sessions/records", nil)
	if status != http.StatusOK {
		t.Fatalf("node list sessions failed: %d %v", status, body)
	}
	ids := itemIDs(t, body)
	if !containsID(ids, f.sessA1ID) {
		t.Fatalf("expected own session %s in nodeA1 list, got %v", f.sessA1ID, ids)
	}
	if containsID(ids, f.sessA2ID) || containsID(ids, f.sessB1ID) {
		t.Fatalf("other node sessions leaked into nodeA1 list: %v", ids)
	}
}

func TestOwnerFullAccess(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)

	// Create workspace
	wsID := mustCreate(t, owner, "workspaces", map[string]any{
		"name":                "Initech",
		"color":               "#9333ea",
		"status_interval_min": 20,
	})

	// Update workspace
	uStatus, uBody := owner.Do(http.MethodPatch, "/api/collections/workspaces/records/"+wsID, map[string]any{
		"status_interval_min": 15,
	})
	if uStatus != http.StatusOK {
		t.Fatalf("owner update workspace failed: %d %v", uStatus, uBody)
	}

	// Create project
	projID := mustCreate(t, owner, "projects", map[string]any{
		"workspace": wsID,
		"key":       "demo-initech-core",
		"title":     "Demo Initech Core",
		"env":       "dev",
	})

	// View project
	vStatus, _ := owner.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil)
	if vStatus != http.StatusOK {
		t.Fatalf("owner view project failed: %d", vStatus)
	}

	// Delete project & workspace
	dStatus, _ := owner.Do(http.MethodDelete, "/api/collections/projects/records/"+projID, nil)
	if dStatus != http.StatusNoContent && dStatus != http.StatusOK {
		t.Fatalf("owner delete project failed: %d", dStatus)
	}
	dWsStatus, _ := owner.Do(http.MethodDelete, "/api/collections/workspaces/records/"+wsID, nil)
	if dWsStatus != http.StatusNoContent && dWsStatus != http.StatusOK {
		t.Fatalf("owner delete workspace failed: %d", dWsStatus)
	}
}

func TestCollectionNameRule(t *testing.T) {
	hub := startHub(t)
	f := seedRulesFixture(t, hub)

	// Confirm a valid nodes token is rejected by a users-only createRule (@request.auth.collectionName = "users").
	// PocketBase returns 400 ("Failed to create record.") when a non-null createRule evaluates to false.
	status, body := f.nodeA1.Do(http.MethodPost, "/api/collections/workspaces/records", map[string]any{
		"name":                "Globex",
		"status_interval_min": 30,
	})
	if status != http.StatusBadRequest && status != http.StatusForbidden && status != http.StatusUnauthorized {
		t.Fatalf("expected 400/401/403 when node hits users-only rule, got %d (body=%v)", status, body)
	}
	// Confirm Globex was not created.
	wsStatus, wsBody := hub.Super.Do(http.MethodGet, "/api/collections/workspaces/records", nil)
	if wsStatus != http.StatusOK {
		t.Fatalf("super list workspaces failed: %d", wsStatus)
	}
	if len(itemIDs(t, wsBody)) != 2 {
		t.Fatalf("expected still 2 workspaces after rejected node create, got %d", len(itemIDs(t, wsBody)))
	}

	// Also confirm node cannot list/view users records.
	lStatus, lBody := f.nodeA1.Do(http.MethodGet, "/api/collections/users/records", nil)
	if lStatus == http.StatusOK && len(itemIDs(t, lBody)) > 0 {
		t.Fatalf("node should not see any users records, got %v", lBody)
	}
}

func TestSecRuleMatrix(t *testing.T) {
	hub := startHub(t)
	f := seedRulesFixture(t, hub)

	// Create owner via superuser and verify owner-no-mfa cannot obtain a token.
	ownerEmail := "matrix-owner@example.com"
	ownerPass := "MatrixOwnerPass123!"
	ownerID := mustCreate(t, hub.Super, "users", map[string]any{
		"email":           ownerEmail,
		"password":        ownerPass,
		"passwordConfirm": ownerPass,
		"name":            "Matrix Owner",
		"verified":        true,
	})
	f.totpSecID = mustCreate(t, hub.Super, "totp_secrets", map[string]any{
		"user":            ownerID,
		"secret":          "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
		"last_used_step":  0,
		"recovery_hashes": []string{"hash-matrix-1"},
	})
	f.signingKeyID = mustCreate(t, hub.Super, "signing_keys", map[string]any{
		"user":       ownerID,
		"public_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"key_id":     "0123456789ABCDEF",
	})

	t.Run("owner-no-mfa/cannot-get-token", func(t *testing.T) {
		status, body := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
			"identity": ownerEmail,
			"password": ownerPass,
		})
		if status != http.StatusUnauthorized {
			t.Fatalf("expected 401 MFA challenge for password-only login, got %d (body=%v)", status, body)
		}
		if tok, _ := body["token"].(string); tok != "" {
			t.Fatalf("password-only login must NOT return a token, got %q", tok)
		}
		if mfaID, _ := body["mfaId"].(string); mfaID == "" {
			t.Fatalf("expected mfaId in MFA challenge response, got %v", body)
		}
	})

	t.Run("node-revoked/cannot-reauth", func(t *testing.T) {
		// Re-auth check for revoked node is enforced by authRule = "revoked = false".
		gStatus, gBody := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+f.nodeRevID, nil)
		if gStatus != http.StatusOK {
			t.Fatalf("super get revoked node failed: %d", gStatus)
		}
		revEmail, _ := gBody["email"].(string)
		aStatus, aBody := hub.Anon.Do(http.MethodPost, "/api/collections/nodes/auth-with-password", map[string]any{
			"identity": revEmail,
			"password": "NodeSecretPass1234567890!",
		})
		if aStatus >= 200 && aStatus < 300 {
			t.Fatalf("revoked node must NOT be able to re-authenticate, got %d (body=%v)", aStatus, aBody)
		}
	})

	owner := hub.NewUser(t)
	// Find owner's own user ID via list.
	_, ownList := owner.Do(http.MethodGet, "/api/collections/users/records", nil)
	ownIDs := itemIDs(t, ownList)
	if len(ownIDs) != 1 {
		t.Fatalf("owner should see exactly own user record, got %v", ownIDs)
	}
	myOwnerID := ownIDs[0]
	_ = ownerID

	type actorDef struct {
		name   string
		client *Client
	}
	mustCreate(t, hub.Super, "work_days", map[string]any{
		"source": listRecs(t, hub, "portfolio_sources", "id!=''")[0]["id"], "day": "2026-01-02",
	})
	actors := []actorDef{
		{"anon", hub.Anon},
		{"owner", owner},
		{"node-A1", f.nodeA1},
		{"node-A2", f.nodeA2},
		{"node-B1", f.nodeB1},
		{"node-revoked", f.nodeRevoked},
	}

	collections := []string{
		"users",
		"workspaces",
		"nodes",
		"projects",
		"sessions",
		"events",
		"requests",
		"messages",
		"enrollments",
		"setup_tokens",
		"totp_secrets",
		"signing_keys",
		"alert_webhooks",
		"audit_logs",
		"rooms",
		"room_members",
		"room_cursors",
		"room_messages",
		"workspace_memory",
		"claims",
		"node_resources",
		"portfolio",
		"portfolio_sources",
		"portfolio_log",
		"work_days",
	}

	// Target record IDs to test view/update/delete against (scoped to A1 where applicable).
	viewTarget := func(actor, col string) string {
		switch col {
		case "users":
			if actor == "owner" {
				return myOwnerID
			}
			return ownerID
		case "workspaces":
			return f.wsAcmeID
		case "nodes":
			if actor == "node-A1" {
				return f.nodeA1ID
			}
			if actor == "node-A2" {
				return f.nodeA2ID
			}
			if actor == "node-B1" {
				return f.nodeB1ID
			}
			if actor == "node-revoked" {
				return f.nodeRevID
			}
			return f.nodeA1ID
		case "projects":
			return f.projAcmeID
		case "sessions":
			return f.sessA1ID
		case "events":
			return f.eventA1ID
		case "requests":
			return f.reqA1ID
		case "messages":
			return f.msgA1ID
		case "enrollments":
			return f.enrollID
		case "setup_tokens":
			return f.setupTokID
		case "totp_secrets":
			return f.totpSecID
		case "signing_keys":
			return f.signingKeyID
		case "alert_webhooks":
			return f.webhookID
		case "audit_logs":
			return f.auditLogID
		case "rooms":
			return f.roomID
		case "room_members":
			return f.roomMemberID
		case "room_cursors":
			return f.roomCursorID
		case "room_messages":
			return f.roomMessageID
		case "workspace_memory":
			return f.memoryID
		case "claims":
			return f.claimID
		case "node_resources":
			return f.nodeResID
		case "portfolio", "portfolio_sources", "portfolio_log", "work_days":
			return listRecs(t, hub, col, "id!=''")[0]["id"].(string)
		default:
			return ""
		}
	}

	// Expected allow/deny matrix for (actor, collection, op) against the target above.
	expectAllowed := func(actor, col, op string) bool {
		if col == "enrollments" || col == "setup_tokens" || col == "totp_secrets" || col == "signing_keys" {
			return false // superuser & hooks only
		}
		switch actor {
		case "anon", "node-revoked":
			return false
		case "owner":
			switch col {
			case "users":
				return op == "list" || op == "view" || op == "update"
			case "nodes":
				return op == "list" || op == "view"
			case "audit_logs", "portfolio", "portfolio_sources", "portfolio_log", "work_days":
				return op == "list" || op == "view"
			default:
				return true // full CRUD on workspaces, projects, sessions, events, requests, messages, alert_webhooks
			}
		case "node-A1":
			if op != "list" && op != "view" {
				return false
			}
			return col == "workspaces" || col == "nodes" || col == "projects" || col == "sessions" || col == "events" || col == "requests" || col == "messages"
		case "node-A2":
			if op == "list" {
				return col == "workspaces" || col == "nodes" || col == "projects" || col == "sessions" || col == "events" || col == "requests" || col == "messages"
			}
			if op == "view" {
				// Target for sessions/events/requests/messages is A1's, so A2 must NOT view it.
				return col == "workspaces" || col == "nodes" || col == "projects"
			}
			return false
		case "node-B1":
			if op == "list" {
				return col == "workspaces" || col == "nodes" || col == "projects" || col == "sessions" || col == "events" || col == "requests" || col == "messages"
			}
			if op == "view" {
				// Target for workspaces/projects/sessions/events/requests is Acme/A1, so B1 can only view its own node.
				return col == "nodes"
			}
			return false
		default:
			return false
		}
	}

	createSeq := 0
	makeCreatePayload := func(col string) map[string]any {
		createSeq++
		switch col {
		case "users":
			return map[string]any{
				"email":           fmt.Sprintf("c-user-%d@example.com", createSeq),
				"password":        "CreatePass12345!",
				"passwordConfirm": "CreatePass12345!",
				"name":            "Created",
			}
		case "workspaces":
			return map[string]any{
				"name":                fmt.Sprintf("Globex-%d", createSeq),
				"color":               "#000000",
				"status_interval_min": 30,
			}
		case "nodes":
			return map[string]any{
				"email":           fmt.Sprintf("c-node-%d@example.com", createSeq),
				"password":        "CreateNodePass12345!",
				"passwordConfirm": "CreateNodePass12345!",
				"machine":         fmt.Sprintf("demo-m-%d", createSeq),
				"harness":         "claude-code",
				"workspace":       f.wsAcmeID,
			}
		case "projects":
			return map[string]any{
				"workspace": f.wsAcmeID,
				"key":       fmt.Sprintf("demo-proj-%d", createSeq),
				"title":     "Demo",
				"env":       "dev",
			}
		case "sessions":
			return map[string]any{
				"node":               f.nodeA1ID,
				"project":            f.projAcmeID,
				"harness_session_id": fmt.Sprintf("demo-sess-%d", createSeq),
				"state":              "working",
			}
		case "events":
			return map[string]any{
				"session": f.sessA1ID,
				"type":    "heartbeat",
				"payload": map[string]any{"ok": true},
			}
		case "requests":
			return map[string]any{
				"session": f.sessA1ID,
				"kind":    "question",
				"summary": "Demo question",
				"status":  "open",
			}
		case "messages":
			return map[string]any{
				"session": f.sessA1ID,
				"kind":    "instruct",
				"body":    "Demo instruction",
				"seq":     createSeq + 10,
				"status":  "queued",
				"origin":  "web",
			}
		case "enrollments":
			return map[string]any{
				"code_hash":        fmt.Sprintf("ch-%d", createSeq),
				"poll_secret_hash": fmt.Sprintf("ph-%d", createSeq),
				"machine":          "demo-m",
				"harness":          "claude-code",
				"status":           "pending",
			}
		case "setup_tokens":
			return map[string]any{
				"token_hash": fmt.Sprintf("th-%d", createSeq),
				"used":       false,
			}
		case "totp_secrets":
			return map[string]any{
				"user":            ownerID,
				"secret":          "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
				"last_used_step":  0,
				"recovery_hashes": []string{"hash1"},
			}
		case "signing_keys":
			return map[string]any{
				"user":       ownerID,
				"public_key": "BBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBBB",
				"key_id":     "FEDCBA9876543210",
			}
		case "alert_webhooks":
			return map[string]any{
				"name":      fmt.Sprintf("Hook-%d", createSeq),
				"workspace": f.wsAcmeID,
				"kind":      "generic",
				"url":       fmt.Sprintf("https://hooks.example.com/hook/%d", createSeq),
				"events":    []string{"needs_you"},
				"enabled":   true,
			}
		case "audit_logs":
			return map[string]any{
				"action": fmt.Sprintf("test.action.%d", createSeq),
				"actor":  "owner@example.com",
				"target": "target-1",
				"detail": "test detail",
			}
		case "rooms":
			return map[string]any{
				"workspace":   f.wsAcmeID,
				"kind":        "group",
				"name":        fmt.Sprintf("room-%d", createSeq),
				"policy":      "moderated",
				"last_seq":    0,
				"turn_budget": 15,
				"turns_used":  0,
				"archived":    false,
			}
		case "room_members":
			return map[string]any{
				"room":    f.roomID,
				"project": f.projAcmeID,
				"harness": "any",
				"member_kind": "project",
			}
		case "room_cursors":
			return map[string]any{
				"room":          f.roomID,
				"node":          f.nodeA2ID,
				"project":       f.projAcmeID,
				"last_read_seq": 0,
			}
		case "room_messages":
			return map[string]any{
				"room":         f.roomID,
				"seq":          0,
				"sender_type":  "agent",
				"sender_label": "claude-code@mbp",
				"kind":         "note",
				"body":         fmt.Sprintf("msg-%d", createSeq),
				"status":       "pending",
				"at":           "2026-12-15 08:01:00.000Z",
			}
		case "workspace_memory":
			return map[string]any{
				"workspace": f.wsAcmeID,
				"key":       fmt.Sprintf("mem-%d", createSeq),
				"category":  "gotcha",
				"body":      "test memory body",
				"status":    "proposed",
			}
		case "claims":
			return map[string]any{
				"workspace":  f.wsAcmeID,
				"project":    f.projAcmeID,
				"session":    f.sessA1ID,
				"resource":   fmt.Sprintf("path:file-%d.go", createSeq),
				"expires_at": "2027-01-01 00:00:00.000Z",
			}
		case "node_resources":
			return map[string]any{
				"node":      f.nodeA2ID,
				"workspace": f.wsAcmeID,
				"hardware":  map[string]any{"cpus": 4},
			}
		case "portfolio":
			return map[string]any{"workspace_id": f.wsAcmeID, "state": "active"}
		case "portfolio_sources", "portfolio_log":
			return map[string]any{"item": listRecs(t, hub, "portfolio", "id!=''")[0]["id"], "workspace_id": f.wsAcmeID, "key": "demo-forged", "type": "done", "source": "owner"}
		case "work_days":
			return map[string]any{"source": listRecs(t, hub, "portfolio_sources", "id!=''")[0]["id"], "day": "2026-01-01"}
		default:
			return nil
		}
	}

	makeUpdatePayload := func(col string) map[string]any {
		switch col {
		case "users":
			return map[string]any{"name": "Updated Owner"}
		case "workspaces":
			return map[string]any{"color": "#111111"}
		case "nodes":
			return map[string]any{"machine": "demo-hijack"}
		case "projects":
			return map[string]any{"title": "Updated Title"}
		case "sessions":
			return map[string]any{"state": "idle"}
		case "events":
			return map[string]any{"truncated": true}
		case "requests":
			return map[string]any{"status": "closed"}
		case "messages":
			return map[string]any{"status": "cancelled"}
		case "enrollments":
			return map[string]any{"status": "approved"}
		case "setup_tokens":
			return map[string]any{"used": true}
		case "totp_secrets":
			return map[string]any{"last_used_step": 99}
		case "signing_keys":
			return map[string]any{"key_id": "1111111111111111"}
		case "alert_webhooks":
			return map[string]any{"name": "Updated Hook"}
		case "audit_logs":
			return map[string]any{"detail": "tampered"}
		case "rooms":
			return map[string]any{"policy": "open"}
		case "room_members":
			return map[string]any{"harness": "codex"}
		case "room_cursors":
			return map[string]any{"last_read_seq": 2}
		case "room_messages":
			return map[string]any{"body": "Updated note"}
		case "workspace_memory":
			return map[string]any{"body": "Updated memory"}
		case "claims":
			return map[string]any{"note": "Updated note"}
		case "node_resources":
			return map[string]any{"share_with_peers": true}
		case "portfolio":
			return map[string]any{"state": "done"}
		case "portfolio_sources", "portfolio_log", "work_days":
			return map[string]any{"key": "demo-tampered", "note": "tampered", "day": "2026-01-01"}
		default:
			return map[string]any{}
		}
	}

	for _, actor := range actors {
		for _, col := range collections {
			// LIST
			t.Run(fmt.Sprintf("%s/%s/list", actor.name, col), func(t *testing.T) {
				want := expectAllowed(actor.name, col, "list")
				status, body := actor.client.Do(http.MethodGet, "/api/collections/"+col+"/records", nil)
				if want {
					if status != http.StatusOK {
						t.Fatalf("expected 200 list, got %d (body=%v)", status, body)
					}
				} else {
					if col == "enrollments" || col == "setup_tokens" || col == "totp_secrets" || col == "signing_keys" {
						if status != http.StatusForbidden {
							t.Fatalf("expected 403 on null-rule collection %s, got %d", col, status)
						}
					} else if status == http.StatusOK && len(itemIDs(t, body)) > 0 {
						t.Fatalf("expected 0 items or non-200 for %s list %s, got %d items: %v", actor.name, col, len(itemIDs(t, body)), itemIDs(t, body))
					}
				}
			})

			// VIEW
			t.Run(fmt.Sprintf("%s/%s/view", actor.name, col), func(t *testing.T) {
				want := expectAllowed(actor.name, col, "view")
				target := viewTarget(actor.name, col)
				status, body := actor.client.Do(http.MethodGet, "/api/collections/"+col+"/records/"+target, nil)
				if want {
					if status != http.StatusOK {
						t.Fatalf("expected 200 view, got %d (body=%v)", status, body)
					}
				} else if status >= 200 && status < 300 {
					t.Fatalf("expected deny on view, got %d (body=%v)", status, body)
				}
			})

			// CREATE
			t.Run(fmt.Sprintf("%s/%s/create", actor.name, col), func(t *testing.T) {
				want := expectAllowed(actor.name, col, "create")
				status, body := actor.client.Do(http.MethodPost, "/api/collections/"+col+"/records", makeCreatePayload(col))
				if want {
					if status != http.StatusOK && status != http.StatusCreated {
						t.Fatalf("expected 2xx create, got %d (body=%v)", status, body)
					}
					// Clean up created record so it doesn't interfere with later checks.
					if id, _ := body["id"].(string); id != "" {
						hub.Super.Do(http.MethodDelete, "/api/collections/"+col+"/records/"+id, nil)
					}
				} else if status >= 200 && status < 300 {
					t.Fatalf("expected deny on create, got %d (body=%v)", status, body)
				}
			})

			// UPDATE
			t.Run(fmt.Sprintf("%s/%s/update", actor.name, col), func(t *testing.T) {
				want := expectAllowed(actor.name, col, "update")
				target := viewTarget(actor.name, col)
				status, body := actor.client.Do(http.MethodPatch, "/api/collections/"+col+"/records/"+target, makeUpdatePayload(col))
				if want {
					if status != http.StatusOK {
						t.Fatalf("expected 200 update, got %d (body=%v)", status, body)
					}
				} else if status >= 200 && status < 300 {
					t.Fatalf("expected deny on update, got %d (body=%v)", status, body)
				}
			})

			// DELETE
			t.Run(fmt.Sprintf("%s/%s/delete", actor.name, col), func(t *testing.T) {
				want := expectAllowed(actor.name, col, "delete")
				// Use a fresh disposable record when testing delete so shared fixtures remain intact.
				var target string
				if want {
					target = mustCreate(t, hub.Super, col, makeCreatePayload(col))
				} else {
					target = viewTarget(actor.name, col)
				}
				status, body := actor.client.Do(http.MethodDelete, "/api/collections/"+col+"/records/"+target, nil)
				if want {
					if status != http.StatusNoContent && status != http.StatusOK {
						t.Fatalf("expected 2xx delete, got %d (body=%v)", status, body)
					}
				} else if status >= 200 && status < 300 {
					t.Fatalf("expected deny on delete, got %d (body=%v)", status, body)
				}
			})
		}
	}
}
