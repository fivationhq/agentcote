package itest

import (
	"net/http"
	"testing"
)

func TestProjectArchiveUnarchiveAndIgnoreEvents(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsAcme := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	wsGlobex := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Globex",
		"status_interval_min": 30,
	})
	acmeNode, _ := hub.NewNode(t, wsAcme)
	globexNode, _ := hub.NewNode(t, wsGlobex)

	// 1. Register project, start session, open a question, queue a message
	pSt, pBody := acmeNode.Do(http.MethodPost, "/api/cote/project", map[string]any{
		"key":    "github.com/acme/demo-lifecycle",
		"title":  "Demo Lifecycle",
		"goal":   "Test archive and delete",
		"status": "Active",
	})
	if pSt != http.StatusOK {
		t.Fatalf("upsert project failed: %d %v", pSt, pBody)
	}
	projID, _ := pBody["project_id"].(string)

	evSt, evBody := acmeNode.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "life-sess-1",
		"project_key":        "github.com/acme/demo-lifecycle",
		"type":               "question",
		"payload":            map[string]any{"text": "Continue?", "options": []string{"Yes", "No"}},
	})
	if evSt != http.StatusOK {
		t.Fatalf("question event failed: %d %v", evSt, evBody)
	}
	sessID, _ := evBody["session_id"].(string)

	mSt, mBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "Wait for archive test",
	})
	if mSt != http.StatusOK {
		t.Fatalf("queue message failed: %d %v", mSt, mBody)
	}
	msgID, _ := mBody["message_id"].(string)

	// 2. Unauthenticated archive call is rejected (401)
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/project/archive", map[string]any{"key": "github.com/acme/demo-lifecycle"}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauthenticated archive, got %d", st)
	}

	// 3. Cross-workspace node cannot archive Acme's project
	crossSt, crossBody := globexNode.Do(http.MethodPost, "/api/cote/project/archive", map[string]any{
		"key": "github.com/acme/demo-lifecycle",
	})
	if crossSt != http.StatusOK || crossBody["found"] != false {
		t.Fatalf("expected 200 found=false for cross-workspace archive, got %d %v", crossSt, crossBody)
	}

	// 4. Acme node archives project -> ends active session, closes open request, cancels queued message
	archSt, archBody := acmeNode.Do(http.MethodPost, "/api/cote/project/archive", map[string]any{
		"key": "github.com/acme/demo-lifecycle",
	})
	if archSt != http.StatusOK || archBody["found"] != true || archBody["archived"] != true || archBody["sessions_ended"] != float64(1) {
		t.Fatalf("expected 200 found=true archived=true sessions_ended=1, got %d %v", archSt, archBody)
	}

	_, projRec := hub.Super.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil)
	if projRec["archived"] != true {
		t.Fatalf("expected project archived=true, got %v", projRec["archived"])
	}
	_, sessRec := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	if sessRec["state"] != "ended" {
		t.Fatalf("expected session state=ended after archive, got %v", sessRec["state"])
	}
	_, msgRec := hub.Super.Do(http.MethodGet, "/api/collections/messages/records/"+msgID, nil)
	if msgRec["status"] != "cancelled" {
		t.Fatalf("expected queued message cancelled after archive, got %v", msgRec["status"])
	}
	_, reqList := hub.Super.Do(http.MethodGet, "/api/collections/requests/records", nil)
	for _, item := range reqList["items"].([]any) {
		if item.(map[string]any)["status"] != "closed" {
			t.Fatalf("expected all open requests closed after archive, got %v", item)
		}
	}

	// 5. Passive hook event on archived project is ignored and does not resurrect a session
	igSt, igBody := acmeNode.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "life-sess-2",
		"project_key":        "github.com/acme/demo-lifecycle",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if igSt != http.StatusOK || igBody["ignored"] != true || igBody["reason"] != "project_archived" {
		t.Fatalf("expected 200 ignored=true reason=project_archived, got %d %v", igSt, igBody)
	}
	_, sessList := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records", nil)
	if len(sessList["items"].([]any)) != 1 {
		t.Fatalf("expected no new session created for archived project, got %d", len(sessList["items"].([]any)))
	}

	// 6. Explicit POST /api/cote/project unarchives the project and updates status
	reSt, _ := acmeNode.Do(http.MethodPost, "/api/cote/project", map[string]any{
		"key":    "github.com/acme/demo-lifecycle",
		"status": "Back online",
	})
	if reSt != http.StatusOK {
		t.Fatalf("re-add project failed: %d", reSt)
	}
	_, projAfterReAdd := hub.Super.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil)
	if projAfterReAdd["archived"] != false || projAfterReAdd["status"] != "Back online" {
		t.Fatalf("expected project unarchived & status updated, got %v", projAfterReAdd)
	}

	// 7. Owner can archive and unarchive via /api/cote/project/archive
	oArchSt, oArchBody := owner.Do(http.MethodPost, "/api/cote/project/archive", map[string]any{
		"project_id": projID,
		"archived":   true,
	})
	if oArchSt != http.StatusOK || oArchBody["archived"] != true {
		t.Fatalf("owner archive failed: %d %v", oArchSt, oArchBody)
	}
	oUnarchSt, oUnarchBody := owner.Do(http.MethodPost, "/api/cote/project/archive", map[string]any{
		"project_id": projID,
		"archived":   false,
	})
	if oUnarchSt != http.StatusOK || oUnarchBody["archived"] != false {
		t.Fatalf("owner unarchive failed: %d %v", oUnarchSt, oUnarchBody)
	}
}

func TestProjectDeleteOwnerOnlyAndCascades(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsAcme := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	acmeNode, _ := hub.NewNode(t, wsAcme)

	// Seed project with session, event, request, and message
	evSt, evBody := acmeNode.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "del-sess-1",
		"project_key":        "github.com/acme/demo-delete",
		"type":               "question",
		"payload":            map[string]any{"text": "Delete me?"},
	})
	if evSt != http.StatusOK {
		t.Fatalf("seed event failed: %d %v", evSt, evBody)
	}
	projID, _ := evBody["project_id"].(string)
	sessID, _ := evBody["session_id"].(string)

	mSt, _ := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "Going away",
	})
	if mSt != http.StatusOK {
		t.Fatalf("seed message failed: %d", mSt)
	}

	// Unauth -> 401
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/project/delete", map[string]any{"project_id": projID}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth delete, got %d", st)
	}
	// Node -> 403
	if st, _ := acmeNode.Do(http.MethodPost, "/api/cote/project/delete", map[string]any{"project_id": projID}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for node delete, got %d", st)
	}

	// Owner -> 200 and cascades all child records
	delSt, delBody := owner.Do(http.MethodPost, "/api/cote/project/delete", map[string]any{
		"project_id": projID,
	})
	if delSt != http.StatusOK || delBody["deleted"] != true || delBody["sessions_deleted"] != float64(1) {
		t.Fatalf("expected 200 deleted=true sessions_deleted=1, got %d %v", delSt, delBody)
	}

	if st, _ := hub.Super.Do(http.MethodGet, "/api/collections/projects/records/"+projID, nil); st != http.StatusNotFound {
		t.Fatalf("expected 404 for deleted project, got %d", st)
	}
	for _, col := range []string{"sessions", "events", "requests", "messages"} {
		_, list := hub.Super.Do(http.MethodGet, "/api/collections/"+col+"/records", nil)
		if items := list["items"].([]any); len(items) != 0 {
			t.Fatalf("expected 0 remaining %s after project delete, got %d", col, len(items))
		}
	}
}
