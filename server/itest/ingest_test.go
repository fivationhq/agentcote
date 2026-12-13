package itest

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"
)

func parsePBTime(t *testing.T, raw any) time.Time {
	t.Helper()
	s, _ := raw.(string)
	if s == "" {
		t.Fatalf("empty timestamp")
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		"2006-01-02 15:04:05.999Z",
		"2006-01-02 15:04:05Z",
	} {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts
		}
	}
	t.Fatalf("could not parse PocketBase timestamp %q", s)
	return time.Time{}
}

func TestEventCreatesProjectAndSession(t *testing.T) {
	hub := startHub(t)
	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, nodeID := hub.NewNode(t, wsAcmeID)

	status, body := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-001",
		"project_key":        "github.com/acme/demo-api",
		"type":               "session.start",
		"payload":            map[string]any{"cwd": "/demo/demo-api"},
	})
	if status != http.StatusOK {
		t.Fatalf("POST /api/cote/event failed: status=%d body=%v", status, body)
	}
	projID, _ := body["project_id"].(string)
	sessID, _ := body["session_id"].(string)
	eventID, _ := body["event_id"].(string)
	if projID == "" || sessID == "" || eventID == "" {
		t.Fatalf("expected project_id, session_id, event_id, got %v", body)
	}

	// Verify created project has default title = last path segment ("demo-api") and workspace = Acme
	pStatus, pBody := hub.Super.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil)
	if pStatus != http.StatusOK {
		t.Fatalf("get project failed: %d %v", pStatus, pBody)
	}
	if pBody["workspace"] != wsAcmeID || pBody["key"] != "github.com/acme/demo-api" || pBody["title"] != "demo-api" {
		t.Fatalf("unexpected project record: %v", pBody)
	}

	// Verify created session
	sStatus, sBody := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	if sStatus != http.StatusOK {
		t.Fatalf("get session failed: %d %v", sStatus, sBody)
	}
	if sBody["node"] != nodeID || sBody["project"] != projID || sBody["state"] != "working" {
		t.Fatalf("unexpected session record: %v", sBody)
	}
}

func TestEventStateMachine(t *testing.T) {
	hub := startHub(t)
	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsAcmeID)

	// 1. session.start -> working
	st, b := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-sm",
		"project_key":        "github.com/acme/demo-sm",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if st != http.StatusOK {
		t.Fatalf("session.start failed: %d %v", st, b)
	}
	sessID, _ := b["session_id"].(string)
	projID, _ := b["project_id"].(string)

	_, sRec := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	if sRec["state"] != "working" {
		t.Fatalf("expected working after session.start, got %v", sRec["state"])
	}

	// 2. status -> working + updates projects.status
	st, b = nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-sm",
		"project_key":        "github.com/acme/demo-sm",
		"type":               "status",
		"payload":            map[string]any{"text": "Running unit tests on demo-sm"},
	})
	if st != http.StatusOK {
		t.Fatalf("status event failed: %d %v", st, b)
	}
	_, pRec := hub.Super.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil)
	if pRec["status"] != "Running unit tests on demo-sm" {
		t.Fatalf("expected project status updated, got %v", pRec["status"])
	}

	// 3. question -> needs_you + open requests record
	st, b = nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-sm",
		"project_key":        "github.com/acme/demo-sm",
		"type":               "question",
		"payload": map[string]any{
			"text":    "Deploy to staging?",
			"options": []string{"Yes", "No"},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("question event failed: %d %v", st, b)
	}
	_, sRec = hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	if sRec["state"] != "needs_you" {
		t.Fatalf("expected needs_you after question, got %v", sRec["state"])
	}
	_, reqList := hub.Super.Do(http.MethodGet, "/api/collections/requests/records", nil)
	reqItems, _ := reqList["items"].([]any)
	if len(reqItems) != 1 {
		t.Fatalf("expected 1 open request after question, got %d (%v)", len(reqItems), reqList)
	}
	reqRec, _ := reqItems[0].(map[string]any)
	if reqRec["status"] != "open" || reqRec["kind"] != "question" || reqRec["summary"] != "Deploy to staging?" {
		t.Fatalf("unexpected request record: %v", reqRec)
	}

	// 4. turn.end -> idle + request closed
	st, b = nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-sm",
		"project_key":        "github.com/acme/demo-sm",
		"type":               "turn.end",
		"payload":            map[string]any{},
	})
	if st != http.StatusOK {
		t.Fatalf("turn.end event failed: %d %v", st, b)
	}
	_, sRec = hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	if sRec["state"] != "idle" {
		t.Fatalf("expected idle after turn.end, got %v", sRec["state"])
	}
	reqID, _ := reqRec["id"].(string)
	_, reqAfter := hub.Super.Do(http.MethodGet, "/api/collections/requests/records/"+reqID, nil)
	if reqAfter["status"] != "closed" {
		t.Fatalf("expected request closed after turn.end, got %v", reqAfter["status"])
	}
}

func TestEventPayloadTruncated(t *testing.T) {
	hub := startHub(t)
	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsAcmeID)

	bigText := "<script>alert(1)</script>" + strings.Repeat("A", 10*1024)
	status, body := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-trunc",
		"project_key":        "github.com/acme/demo-trunc",
		"type":               "status",
		"payload":            map[string]any{"text": bigText},
	})
	if status != http.StatusOK {
		t.Fatalf("POST /api/cote/event failed: %d %v", status, body)
	}
	if trunc, _ := body["truncated"].(bool); !trunc {
		t.Fatalf("expected truncated=true in response, got %v", body)
	}
	eventID, _ := body["event_id"].(string)

	_, evRec := hub.Super.Do(http.MethodGet, "/api/collections/events/records/"+eventID, nil)
	if trunc, _ := evRec["truncated"].(bool); !trunc {
		t.Fatalf("expected truncated=true on stored event record, got %v", evRec)
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(evRec["payload"]); err != nil {
		t.Fatalf("marshal stored payload: %v", err)
	}
	encoded := strings.TrimRight(buf.String(), "\n")
	if len(encoded) > 4096 {
		t.Fatalf("stored payload exceeds 4096 bytes: got %d bytes", len(encoded))
	}
	if !strings.Contains(encoded, "<script>alert(1)</script>") {
		t.Fatalf("expected <script>alert(1)</script> preserved verbatim in stored payload, got %s", encoded[:min(200, len(encoded))])
	}
}

func TestEventUsesServerTime(t *testing.T) {
	hub := startHub(t)
	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsAcmeID)

	before := time.Now().UTC().Add(-5 * time.Second)
	status, body := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-clock",
		"project_key":        "github.com/acme/demo-clock",
		"type":               "heartbeat",
		"at":                 "2000-01-01T00:00:00Z",
		"payload":            map[string]any{"at": "2000-01-01T00:00:00Z"},
	})
	after := time.Now().UTC().Add(5 * time.Second)
	if status != http.StatusOK {
		t.Fatalf("POST /api/cote/event failed: %d %v", status, body)
	}
	eventID, _ := body["event_id"].(string)
	sessID, _ := body["session_id"].(string)

	_, evRec := hub.Super.Do(http.MethodGet, "/api/collections/events/records/"+eventID, nil)
	evAt := parsePBTime(t, evRec["at"])
	if evAt.Before(before) || evAt.After(after) {
		t.Fatalf("event.at not using server time: got %v, expected between %v and %v", evAt, before, after)
	}

	_, sRec := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	lastAt := parsePBTime(t, sRec["last_event_at"])
	if lastAt.Before(before) || lastAt.After(after) {
		t.Fatalf("session.last_event_at not using server time: got %v, expected between %v and %v", lastAt, before, after)
	}
}

func TestNodeCannotTouchOtherWorkspace(t *testing.T) {
	hub := startHub(t)
	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	wsPersonalID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Personal",
		"status_interval_min": 30,
	})
	persProjID := mustCreate(t, hub.Super, "projects", map[string]any{
		"workspace": wsPersonalID,
		"key":       "github.com/personal/demo-shared-key",
		"title":     "Personal Original Title",
		"status":    "Personal Original Status",
		"env":       "dev",
	})

	acmeNode, _ := hub.NewNode(t, wsAcmeID)

	// Acme node emits status event with Personal project's key
	status, body := acmeNode.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-cross",
		"project_key":        "github.com/personal/demo-shared-key",
		"type":               "status",
		"payload":            map[string]any{"text": "Acme overwrite attempt"},
	})
	if status != http.StatusOK {
		t.Fatalf("POST /api/cote/event failed: %d %v", status, body)
	}
	acmeProjID, _ := body["project_id"].(string)
	if acmeProjID == persProjID {
		t.Fatalf("Acme node touched Personal project ID %s!", persProjID)
	}

	// Verify Personal project is completely unchanged
	_, persRec := hub.Super.Do(http.MethodGet, "/api/collections/projects/records/"+persProjID, nil)
	if persRec["title"] != "Personal Original Title" || persRec["status"] != "Personal Original Status" {
		t.Fatalf("Personal project was modified: %v", persRec)
	}
}

func TestProjectUpsertNodeUpdatesOnlyStatus(t *testing.T) {
	hub := startHub(t)
	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsAcmeID)

	// Create via /api/cote/project
	st1, b1 := nodeClient.Do(http.MethodPost, "/api/cote/project", map[string]any{
		"key":    "github.com/acme/demo-upsert",
		"title":  "Initial Title",
		"goal":   "Initial Goal",
		"status": "Initial Status",
	})
	if st1 != http.StatusOK {
		t.Fatalf("initial /api/cote/project failed: %d %v", st1, b1)
	}
	projID, _ := b1["project_id"].(string)
	if projID == "" {
		t.Fatalf("empty project_id: %v", b1)
	}

	// Update via /api/cote/project with new title, goal, and status -> ONLY status may change
	st2, b2 := nodeClient.Do(http.MethodPost, "/api/cote/project", map[string]any{
		"key":    "github.com/acme/demo-upsert",
		"title":  "Attempted New Title",
		"goal":   "Attempted New Goal",
		"status": "Updated Status",
	})
	if st2 != http.StatusOK {
		t.Fatalf("update /api/cote/project failed: %d %v", st2, b2)
	}
	if b2["project_id"] != projID {
		t.Fatalf("expected same project_id %s, got %v", projID, b2["project_id"])
	}

	_, pRec := hub.Super.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil)
	if pRec["title"] != "Initial Title" {
		t.Fatalf("title should NOT change on node update: got %v", pRec["title"])
	}
	if pRec["goal"] != "Initial Goal" {
		t.Fatalf("goal should NOT change on node update: got %v", pRec["goal"])
	}
	if pRec["status"] != "Updated Status" {
		t.Fatalf("status SHOULD change on node update: got %v", pRec["status"])
	}
}

func TestRevokedNodeRejectedOnEvent(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsAcmeID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, nodeID := hub.NewNode(t, wsAcmeID)

	revStatus, revBody := owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{
		"node_id": nodeID,
	})
	if revStatus != http.StatusOK {
		t.Fatalf("revoke failed: %d %v", revStatus, revBody)
	}

	evStatus, evBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-rev",
		"project_key":        "github.com/acme/demo-rev",
		"type":               "heartbeat",
		"payload":            map[string]any{},
	})
	if evStatus != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked node on /api/cote/event, got %d %v", evStatus, evBody)
	}
}

func TestRealSessionEndsSupersededManualSession(t *testing.T) {
	hub := startHub(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Personal",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	st1, body1 := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "manual",
		"project_key":        "github.com/personal/demo-manual",
		"type":               "status",
		"payload":            map[string]any{"text": "Manual status update"},
	})
	if st1 != http.StatusOK {
		t.Fatalf("manual status failed: %d %v", st1, body1)
	}
	manualSessID, _ := body1["session_id"].(string)

	st2, body2 := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "real-session-123",
		"project_key":        "github.com/personal/demo-manual",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if st2 != http.StatusOK {
		t.Fatalf("real session.start failed: %d %v", st2, body2)
	}

	_, manualRec := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+manualSessID, nil)
	if manualRec["state"] != "ended" {
		t.Fatalf("expected superseded manual session to be ended, got state=%v", manualRec["state"])
	}
}
