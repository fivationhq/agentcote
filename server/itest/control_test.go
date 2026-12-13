package itest

import (
	"net/http"
	"testing"
)

func TestControlAnswerInstructLeaseAck(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	// Start session and raise a question
	evSt, evBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "ctrl-sess-1",
		"project_key":        "github.com/acme/demo-ctrl",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if evSt != http.StatusOK {
		t.Fatalf("session.start failed: %d %v", evSt, evBody)
	}
	sessID, _ := evBody["session_id"].(string)

	qSt, qBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "ctrl-sess-1",
		"project_key":        "github.com/acme/demo-ctrl",
		"type":               "question",
		"payload":            map[string]any{"text": "Which split?", "options": []string{"Held-out", "Validation"}},
	})
	if qSt != http.StatusOK {
		t.Fatalf("question event failed: %d %v", qSt, qBody)
	}

	// Verify open question request exists
	_, reqList := hub.Super.Do(http.MethodGet, "/api/collections/requests/records", nil)
	reqItems, _ := reqList["items"].([]any)
	if len(reqItems) != 1 {
		t.Fatalf("expected 1 open request, got %d", len(reqItems))
	}
	reqID := reqItems[0].(map[string]any)["id"].(string)

	// Owner queues answer -> closes open question request
	aSt, aBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "answer",
		"choice":     "Held-out",
		"body":       "Use the held-out split.",
		"request_id": reqID,
	})
	if aSt != http.StatusOK || aBody["status"] != "queued" || aBody["seq"] != float64(1) {
		t.Fatalf("expected 200 queued seq=1 for answer, got %d %v", aSt, aBody)
	}
	msg1ID, _ := aBody["message_id"].(string)

	_, reqAfter := hub.Super.Do(http.MethodGet, "/api/collections/requests/records/"+reqID, nil)
	if reqAfter["status"] != "closed" {
		t.Fatalf("expected open question request closed after answer, got %v", reqAfter["status"])
	}

	// Owner queues instruct -> seq=2
	iSt, iBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "Then run the full test suite.",
	})
	if iSt != http.StatusOK || iBody["seq"] != float64(2) {
		t.Fatalf("expected 200 queued seq=2 for instruct, got %d %v", iSt, iBody)
	}
	msg2ID, _ := iBody["message_id"].(string)

	// Node leases once -> gets both messages in order
	lSt, lBody := nodeClient.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-sess-1",
		"project_key":        "github.com/acme/demo-ctrl",
		"limit":              5,
	})
	if lSt != http.StatusOK {
		t.Fatalf("lease failed: %d %v", lSt, lBody)
	}
	leaseGen, _ := lBody["lease_gen"].(string)
	if leaseGen == "" {
		t.Fatalf("expected non-empty lease_gen: %v", lBody)
	}
	leased, _ := lBody["messages"].([]any)
	if len(leased) != 2 {
		t.Fatalf("expected 2 leased messages, got %d (%v)", len(leased), lBody)
	}
	if leased[0].(map[string]any)["id"] != msg1ID || leased[1].(map[string]any)["id"] != msg2ID {
		t.Fatalf("unexpected lease order: %v", leased)
	}

	// Second lease returns empty
	l2St, l2Body := nodeClient.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-sess-1",
		"project_key":        "github.com/acme/demo-ctrl",
	})
	if l2St != http.StatusOK {
		t.Fatalf("second lease failed: %d %v", l2St, l2Body)
	}
	leased2, _ := l2Body["messages"].([]any)
	if len(leased2) != 0 {
		t.Fatalf("expected 0 messages on second lease, got %d (%v)", len(leased2), l2Body)
	}

	// Stale lease_gen on ack -> 409
	badAckSt, badAckBody := nodeClient.Do(http.MethodPost, "/api/cote/ack", map[string]any{
		"message_ids": []string{msg1ID, msg2ID},
		"lease_gen":   "STALEGEN00000000",
	})
	if badAckSt != http.StatusConflict {
		t.Fatalf("expected 409 on stale lease_gen, got %d %v", badAckSt, badAckBody)
	}

	// Valid lease_gen on ack -> 200 { acked: 2 }
	ackSt, ackBody := nodeClient.Do(http.MethodPost, "/api/cote/ack", map[string]any{
		"message_ids": []string{msg1ID, msg2ID},
		"lease_gen":   leaseGen,
	})
	if ackSt != http.StatusOK || ackBody["acked"] != float64(2) {
		t.Fatalf("expected 200 acked=2, got %d %v", ackSt, ackBody)
	}

	for _, id := range []string{msg1ID, msg2ID} {
		_, mRec := hub.Super.Do(http.MethodGet, "/api/collections/messages/records/"+id, nil)
		if mRec["status"] != "acked" {
			t.Fatalf("expected message %s status=acked, got %v", id, mRec["status"])
		}
	}
}

func TestControlStopPriority(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	_, evBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "ctrl-stop-1",
		"project_key":        "github.com/acme/demo-stop",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	sessID := evBody["session_id"].(string)

	_, m1 := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID, "kind": "instruct", "body": "First instruction",
	})
	_, m2 := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID, "kind": "instruct", "body": "Second instruction",
	})
	sSt, m3 := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID, "kind": "stop",
	})
	if sSt != http.StatusOK {
		t.Fatalf("queue stop failed: %d %v", sSt, m3)
	}

	lSt, lBody := nodeClient.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-stop-1",
	})
	if lSt != http.StatusOK {
		t.Fatalf("lease failed: %d %v", lSt, lBody)
	}
	msgs, _ := lBody["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(msgs))
	}
	if msgs[0].(map[string]any)["kind"] != "stop" || msgs[0].(map[string]any)["id"] != m3["message_id"] {
		t.Fatalf("expected stop first, got %v", msgs[0])
	}
	if msgs[1].(map[string]any)["id"] != m1["message_id"] || msgs[2].(map[string]any)["id"] != m2["message_id"] {
		t.Fatalf("expected instruct order preserved after stop, got %v", msgs)
	}
}

func TestControlExpiredLeaseBecomesAmbiguousAndCancelable(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	_, evBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "ctrl-amb-1",
		"project_key":        "github.com/acme/demo-amb",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	sessID := evBody["session_id"].(string)

	_, mBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID, "kind": "instruct", "body": "Do not redeliver if ambiguous",
	})
	msgID := mBody["message_id"].(string)

	// Lease it
	lSt, lBody := nodeClient.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-amb-1",
	})
	if lSt != http.StatusOK || len(lBody["messages"].([]any)) != 1 {
		t.Fatalf("expected 1 leased message, got %d %v", lSt, lBody)
	}

	// Backdate lease_until via superuser
	pSt, pBody := hub.Super.Do(http.MethodPatch, "/api/collections/messages/records/"+msgID, map[string]any{
		"lease_until": "2020-01-01 00:00:00.000Z",
	})
	if pSt != http.StatusOK {
		t.Fatalf("backdate lease_until failed: %d %v", pSt, pBody)
	}

	// Next lease must NOT redeliver it and must mark it ambiguous
	l2St, l2Body := nodeClient.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-amb-1",
	})
	if l2St != http.StatusOK || len(l2Body["messages"].([]any)) != 0 {
		t.Fatalf("expected 0 messages (not redelivered), got %d %v", l2St, l2Body)
	}
	_, mRec := hub.Super.Do(http.MethodGet, "/api/collections/messages/records/"+msgID, nil)
	if mRec["status"] != "ambiguous" {
		t.Fatalf("expected expired lease to become ambiguous, got %v", mRec["status"])
	}

	// Owner can cancel ambiguous message
	cSt, cBody := owner.Do(http.MethodPost, "/api/cote/message/cancel", map[string]any{
		"message_id": msgID,
	})
	if cSt != http.StatusOK || cBody["status"] != "cancelled" {
		t.Fatalf("expected 200 cancelled, got %d %v", cSt, cBody)
	}
	_, mAfter := hub.Super.Do(http.MethodGet, "/api/collections/messages/records/"+msgID, nil)
	if mAfter["status"] != "cancelled" {
		t.Fatalf("expected DB status=cancelled, got %v", mAfter["status"])
	}
}

func TestControlAuthzRevokedAndCrossWorkspace(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsAcme := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 30})
	wsPers := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Personal", "status_interval_min": 30})

	nodeA, nodeAID := hub.NewNode(t, wsAcme)
	nodeB, _ := hub.NewNode(t, wsPers)

	_, evBody := nodeA.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "ctrl-iso-1",
		"project_key":        "github.com/acme/demo-iso",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	sessID := evBody["session_id"].(string)

	// Anon (401) and node (403) cannot queue/cancel/end
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/message", map[string]any{"session_id": sessID, "kind": "instruct", "body": "hi"}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon /message, got %d", st)
	}
	if st, _ := nodeA.Do(http.MethodPost, "/api/cote/message", map[string]any{"session_id": sessID, "kind": "instruct", "body": "hi"}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for node /message, got %d", st)
	}

	_, mBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID, "kind": "instruct", "body": "Acme only",
	})
	msgID := mBody["message_id"].(string)

	// Cross-workspace nodeB gets empty lease
	lBSt, lBBody := nodeB.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-iso-1",
	})
	if lBSt != http.StatusOK || len(lBBody["messages"].([]any)) != 0 {
		t.Fatalf("cross-workspace nodeB must get empty lease, got %d %v", lBSt, lBBody)
	}

	// NodeA leases it; nodeB cannot ack it (403)
	_, lABody := nodeA.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-iso-1",
	})
	leaseGen := lABody["lease_gen"].(string)

	ackBSt, _ := nodeB.Do(http.MethodPost, "/api/cote/ack", map[string]any{
		"message_ids": []string{msgID},
		"lease_gen":   leaseGen,
	})
	if ackBSt != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-workspace nodeB ack, got %d", ackBSt)
	}

	// Revoke nodeA -> lease and ack return 401
	revSt, _ := owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": nodeAID})
	if revSt != http.StatusOK {
		t.Fatalf("revoke failed: %d", revSt)
	}
	if st, _ := nodeA.Do(http.MethodPost, "/api/cote/lease", map[string]any{"harness_session_id": "ctrl-iso-1"}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked node lease, got %d", st)
	}
	if st, _ := nodeA.Do(http.MethodPost, "/api/cote/ack", map[string]any{"message_ids": []string{msgID}, "lease_gen": leaseGen}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for revoked node ack, got %d", st)
	}
}

func TestControlOwnerSessionEnd(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 30})
	nodeClient, _ := hub.NewNode(t, wsID)

	_, evBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "ctrl-end-1",
		"project_key":        "github.com/acme/demo-end",
		"type":               "question",
		"payload":            map[string]any{"text": "Need input?"},
	})
	sessID := evBody["session_id"].(string)

	eSt, eBody := owner.Do(http.MethodPost, "/api/cote/session/end", map[string]any{
		"session_id": sessID,
	})
	if eSt != http.StatusOK || eBody["ok"] != true {
		t.Fatalf("expected 200 ok on session/end, got %d %v", eSt, eBody)
	}

	_, sRec := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessID, nil)
	if sRec["state"] != "ended" {
		t.Fatalf("expected session state=ended, got %v", sRec["state"])
	}

	_, reqList := hub.Super.Do(http.MethodGet, "/api/collections/requests/records", nil)
	for _, raw := range reqList["items"].([]any) {
		if raw.(map[string]any)["status"] != "closed" {
			t.Fatalf("expected open request closed on session/end, got %v", raw)
		}
	}

	// Queueing message on ended session -> 400 session_ended
	mSt, mBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "Too late",
	})
	if mSt != http.StatusBadRequest || mBody["error"] != "session_ended" {
		t.Fatalf("expected 400 session_ended, got %d %v", mSt, mBody)
	}
}

func TestControlMessageUpdateRaceSafe(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 5})
	nodeClient, _ := hub.NewNode(t, wsID)

	_, evBody := nodeClient.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "ctrl-upd-1",
		"project_key":        "github.com/acme/demo-upd",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	sessID := evBody["session_id"].(string)

	mSt, mBody := owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sessID,
		"kind":       "instruct",
		"body":       "Initial instruction",
	})
	if mSt != http.StatusOK {
		t.Fatalf("queue message failed: %d %v", mSt, mBody)
	}
	msgID := mBody["message_id"].(string)

	// Unauth -> 401
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/message/update", map[string]any{
		"message_id": msgID,
		"body":       "Nope",
	}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauth update, got %d", st)
	}
	// Node -> 403
	if st, _ := nodeClient.Do(http.MethodPost, "/api/cote/message/update", map[string]any{
		"message_id": msgID,
		"body":       "Nope",
	}); st != http.StatusForbidden {
		t.Fatalf("expected 403 node update, got %d", st)
	}

	// Owner updates queued message -> 200
	uSt, uBody := owner.Do(http.MethodPost, "/api/cote/message/update", map[string]any{
		"message_id": msgID,
		"body":       "Updated instruction text",
	})
	if uSt != http.StatusOK || uBody["body"] != "Updated instruction text" {
		t.Fatalf("expected 200 updated body, got %d %v", uSt, uBody)
	}

	// Node leases -> receives updated body
	lSt, lBody := nodeClient.Do(http.MethodPost, "/api/cote/lease", map[string]any{
		"harness_session_id": "ctrl-upd-1",
		"project_key":        "github.com/acme/demo-upd",
	})
	if lSt != http.StatusOK {
		t.Fatalf("lease failed: %d %v", lSt, lBody)
	}
	msgs := lBody["messages"].([]any)
	if len(msgs) != 1 || msgs[0].(map[string]any)["body"] != "Updated instruction text" {
		t.Fatalf("expected leased message to have updated body, got %v", msgs)
	}

	// Editing a leased message -> 409 message_not_editable
	cSt, cBody := owner.Do(http.MethodPost, "/api/cote/message/update", map[string]any{
		"message_id": msgID,
		"body":       "Too late to edit",
	})
	if cSt != http.StatusConflict || cBody["error"] != "message_not_editable" {
		t.Fatalf("expected 409 message_not_editable on leased msg, got %d %v", cSt, cBody)
	}
}
