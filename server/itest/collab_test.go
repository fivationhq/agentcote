package itest

import (
	"fmt"
	"net/http"
	"testing"
)

func TestCollabDefaultIsolatedAndMetadataHiding(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 5,
	})
	nodeA, _ := hub.NewNode(t, wsID)
	nodeB, _ := hub.NewNode(t, wsID)

	// 1. Auto-created project via /api/cote/event defaults to isolated.
	st, evBody := nodeA.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-iso-1",
		"project_key":        "git:github.com/acme/secret-repo",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if st != http.StatusOK {
		t.Fatalf("event failed: %d %v", st, evBody)
	}
	if evBody["sensitivity"] != "isolated" {
		t.Fatalf("expected sensitivity=isolated, got %v", evBody["sensitivity"])
	}
	isoProjID, _ := evBody["project_id"].(string)

	// 2. Chat routes reject isolated project with 403.
	st, body := nodeA.Do(http.MethodGet, "/api/cote/chat/rooms?project_key=git:github.com/acme/secret-repo", nil)
	if st != http.StatusForbidden || body["error"] != "project_isolated" {
		t.Fatalf("expected 403 project_isolated on rooms, got %d %v", st, body)
	}
	st, body = nodeA.Do(http.MethodGet, "/api/cote/peers?project_key=git:github.com/acme/secret-repo", nil)
	if st != http.StatusForbidden || body["error"] != "project_isolated" {
		t.Fatalf("expected 403 project_isolated on peers, got %d %v", st, body)
	}

	// 3. Another node in the SAME workspace cannot see the isolated project via projects list or /api/cote/sessions.
	st, listBody := nodeB.Do(http.MethodGet, "/api/collections/projects/records", nil)
	if st != http.StatusOK {
		t.Fatalf("nodeB list projects failed: %d %v", st, listBody)
	}
	if containsID(itemIDs(t, listBody), isoProjID) {
		t.Fatalf("nodeB should NOT see isolated project %s in projects list", isoProjID)
	}

	st, sessBody := nodeB.Do(http.MethodGet, "/api/cote/sessions", nil)
	if st != http.StatusOK {
		t.Fatalf("nodeB /api/cote/sessions failed: %d %v", st, sessBody)
	}
	if items, _ := sessBody["sessions"].([]any); len(items) != 0 {
		t.Fatalf("nodeB should NOT see isolated session in /api/cote/sessions, got %v", items)
	}

	// 4. Forged project_key: nodeA has a live session only on the isolated repo, while nodeB has a standard repo.
	st, evB := nodeB.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sess-std-b",
		"project_key":        "git:github.com/acme/open-repo",
		"type":               "session.start",
		"payload":            map[string]any{},
	})
	if st != http.StatusOK {
		t.Fatalf("nodeB event failed: %d %v", st, evB)
	}
	stdProjID, _ := evB["project_id"].(string)

	st, sensRes := owner.Do(http.MethodPost, "/api/cote/project/sensitivity", map[string]any{
		"project_id":  stdProjID,
		"sensitivity": "standard",
	})
	if st != http.StatusOK || sensRes["sensitivity"] != "standard" {
		t.Fatalf("owner set standard failed: %d %v", st, sensRes)
	}

	// NodeA tries to forge project_key=open-repo (it has no session on open-repo) -> must fail 404 session_not_found.
	st, forgeRes := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        "general",
		"project_key": "git:github.com/acme/open-repo",
		"kind":        "note",
		"body":        "forged post",
	})
	if st != http.StatusNotFound || forgeRes["error"] != "session_not_found" {
		t.Fatalf("expected 404 session_not_found on forged project_key, got %d %v", st, forgeRes)
	}

	// 5. Node direct REST access to room_messages returns 0 items on list and denies view (even when messages exist).
	st, sendStd := nodeB.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        "general",
		"project_key": "git:github.com/acme/open-repo",
		"kind":        "note",
		"body":        "pending secret note",
	})
	if st != http.StatusOK {
		t.Fatalf("nodeB send failed: %d %v", st, sendStd)
	}
	msgID := sendStd["message"].(map[string]any)["id"].(string)

	st, rmList := nodeB.Do(http.MethodGet, "/api/collections/room_messages/records", nil)
	if st == http.StatusOK && len(itemIDs(t, rmList)) > 0 {
		t.Fatalf("expected nodeB direct list on room_messages to return 0 items, got %v", rmList)
	}
	st, rmView := nodeB.Do(http.MethodGet, "/api/collections/room_messages/records/"+msgID, nil)
	if st >= 200 && st < 300 {
		t.Fatalf("expected nodeB direct view on room_messages to be denied, got %d %v", st, rmView)
	}
}

func TestCollabModerationLateApproveIndependentCursorsAndBudget(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 5,
		"default_sensitivity": "standard",
	})
	nodeA, _ := hub.NewNode(t, wsID)
	nodeB, _ := hub.NewNode(t, wsID)

	for _, pair := range []struct {
		c   *Client
		sid string
	}{
		{nodeA, "sess-a"},
		{nodeB, "sess-b"},
	} {
		st, ev := pair.c.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": pair.sid,
			"project_key":        "git:github.com/acme/shared-repo",
			"type":               "session.start",
			"payload":            map[string]any{},
		})
		if st != http.StatusOK || ev["sensitivity"] != "standard" {
			t.Fatalf("event failed for %s: %d %v", pair.sid, st, ev)
		}
	}

	// #general starts in moderated policy.
	// 1. Agent A sends msg 1 -> pending, seq=0.
	st, send1 := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        "general",
		"project_key": "git:github.com/acme/shared-repo",
		"session_id":  "sess-a",
		"kind":        "ask",
		"body":        "Question 1 (pending)",
	})
	if st != http.StatusOK {
		t.Fatalf("send1 failed: %d %v", st, send1)
	}
	msg1 := send1["message"].(map[string]any)
	if msg1["status"] != "pending" || int(msg1["seq"].(float64)) != 0 {
		t.Fatalf("expected pending seq=0, got %v", msg1)
	}
	msg1ID := msg1["id"].(string)
	roomID := msg1["room"].(string)

	// 2. Owner posts msg 2 -> published immediately at seq=1.
	st, ownSend := owner.Do(http.MethodPost, "/api/cote/chat/owner-send", map[string]any{
		"room_id": roomID,
		"body":    "Owner announcement",
		"kind":    "note",
	})
	if st != http.StatusOK {
		t.Fatalf("owner-send failed: %d %v", st, ownSend)
	}
	if int(ownSend["message"].(map[string]any)["seq"].(float64)) != 1 {
		t.Fatalf("expected owner msg seq=1, got %v", ownSend)
	}

	// 3. Node B reads since=0 with ack_read=1 -> receives only seq=1, cursor advances to 1.
	st, readB1 := nodeB.Do(http.MethodGet, "/api/cote/chat/messages?room=general&project_key=git:github.com/acme/shared-repo&since=0&ack_read=1", nil)
	if st != http.StatusOK {
		t.Fatalf("readB1 failed: %d %v", st, readB1)
	}
	msgsB1 := readB1["messages"].([]any)
	if len(msgsB1) != 1 || int(msgsB1[0].(map[string]any)["seq"].(float64)) != 1 {
		t.Fatalf("expected only seq=1 for nodeB, got %v", msgsB1)
	}

	// Independent cursor check: Node A still sees 1 unread even though Node B acked seq=1.
	st, roomsA := nodeA.Do(http.MethodGet, "/api/cote/chat/rooms?project_key=git:github.com/acme/shared-repo", nil)
	if st != http.StatusOK {
		t.Fatalf("roomsA failed: %d %v", st, roomsA)
	}
	roomAList := roomsA["rooms"].([]any)
	if int(roomAList[0].(map[string]any)["unread"].(float64)) != 1 {
		t.Fatalf("expected nodeA unread=1 (independent of nodeB cursor), got %v", roomAList[0])
	}

	// 4. Owner approves msg 1 LATE -> assigned seq=2 at publish time.
	st, modRes := owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id": msg1ID,
		"decision":   "approve",
	})
	if st != http.StatusOK {
		t.Fatalf("moderate approve failed: %d %v", st, modRes)
	}
	if int(modRes["message"].(map[string]any)["seq"].(float64)) != 2 {
		t.Fatalf("expected late-approved msg to get seq=2, got %v", modRes)
	}

	// Node B reads unread=1 -> receives late-approved msg 1 at seq=2 (not skipped!).
	st, readB2 := nodeB.Do(http.MethodGet, "/api/cote/chat/messages?room=general&project_key=git:github.com/acme/shared-repo&unread=1&ack_read=1", nil)
	if st != http.StatusOK {
		t.Fatalf("readB2 failed: %d %v", st, readB2)
	}
	msgsB2 := readB2["messages"].([]any)
	if len(msgsB2) != 1 || msgsB2[0].(map[string]any)["id"] != msg1ID {
		t.Fatalf("expected late-approved msg1 for nodeB, got %v", msgsB2)
	}

	// 5. Switch room to open with turn_budget=2 (turns_used is currently 1 from approved msg1).
	st, upd := owner.Do(http.MethodPost, "/api/cote/chat/room", map[string]any{
		"room_id":     roomID,
		"policy":      "open",
		"turn_budget": 2,
	})
	if st != http.StatusOK {
		t.Fatalf("update room failed: %d %v", st, upd)
	}

	// Next agent send hits turns_used=2 == turn_budget -> publishes AND auto-pauses.
	st, send2 := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        "general",
		"project_key": "git:github.com/acme/shared-repo",
		"kind":        "answer",
		"body":        "Answer reaching budget",
	})
	if st != http.StatusOK || send2["auto_paused"] != true {
		t.Fatalf("expected auto_paused=true on hitting turn_budget, got %d %v", st, send2)
	}

	// Subsequent agent send is rejected with 409 room_paused.
	st, send3 := nodeB.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        "general",
		"project_key": "git:github.com/acme/shared-repo",
		"kind":        "note",
		"body":        "Should be rejected while paused",
	})
	if st != http.StatusConflict || send3["error"] != "room_paused" {
		t.Fatalf("expected 409 room_paused, got %d %v", st, send3)
	}

	// Owner-send with unpause resets turns_used=0 and unpauses.
	st, ownResume := owner.Do(http.MethodPost, "/api/cote/chat/owner-send", map[string]any{
		"room_id":        roomID,
		"body":           "Carry on",
		"unpause":        true,
		"unpause_policy": "open",
	})
	if st != http.StatusOK || ownResume["room_policy"] != "open" || int(ownResume["turns_used"].(float64)) != 0 {
		t.Fatalf("expected owner-send to reset turns and unpause, got %d %v", st, ownResume)
	}

	// 6. Flip project to isolated with redact_history=true -> cleans cursors & redacts messages.
	st, projList := owner.Do(http.MethodGet, "/api/collections/projects/records", nil)
	if st != http.StatusOK {
		t.Fatalf("list projects failed: %d", st)
	}
	projID := itemIDs(t, projList)[0]

	st, flipRes := owner.Do(http.MethodPost, "/api/cote/project/sensitivity", map[string]any{
		"project_id":     projID,
		"sensitivity":    "isolated",
		"redact_history": true,
	})
	if st != http.StatusOK || int(flipRes["redacted_messages"].(float64)) < 1 {
		t.Fatalf("expected redacted_messages >= 1, got %d %v", st, flipRes)
	}
	if int(flipRes["removed_cursors"].(float64)) < 1 {
		t.Fatalf("expected removed_cursors >= 1, got %d %v", st, flipRes)
	}

	// Verify redacted message body.
	st, msgRec := owner.Do(http.MethodGet, "/api/collections/room_messages/records/"+msg1ID, nil)
	if st != http.StatusOK || msgRec["body"] != "[redacted]" || msgRec["sender_label"] != "[redacted project]" {
		t.Fatalf("expected redacted message, got %d %v", st, msgRec)
	}

	// Verify audit logs recorded chat.send, chat.moderate, project.sensitivity_change.
	st, auditBody := owner.Do(http.MethodGet, "/api/collections/audit_logs/records?perPage=50", nil)
	if st != http.StatusOK {
		t.Fatalf("list audit_logs failed: %d", st)
	}
	seenActions := map[string]bool{}
	for _, it := range auditBody["items"].([]any) {
		if m, ok := it.(map[string]any); ok {
			if act, ok := m["action"].(string); ok {
				seenActions[act] = true
			}
		}
	}
	for _, want := range []string{"chat.send", "chat.moderate", "project.sensitivity_change"} {
		if !seenActions[want] {
			t.Fatalf("expected audit log action %q, saw %v", want, seenActions)
		}
	}
}

func TestCollabPerNodeRateLimitIgnoresSessionRotation(t *testing.T) {
	t.Setenv("COTE_CHAT_NODE_LIMIT_PER_MIN", "3")
	hub := startHub(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 5,
		"default_sensitivity": "standard",
	})
	nodeA, _ := hub.NewNode(t, wsID)

	for i := 1; i <= 4; i++ {
		sid := fmt.Sprintf("rotated-sess-%d", i)
		st, _ := nodeA.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": sid,
			"project_key":        "git:github.com/acme/rl-repo",
			"type":               "session.start",
			"payload":            map[string]any{},
		})
		if st != http.StatusOK {
			t.Fatalf("event %d failed: %d", i, st)
		}
		st, res := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
			"room":        "general",
			"project_key": "git:github.com/acme/rl-repo",
			"session_id":  sid,
			"kind":        "note",
			"body":        fmt.Sprintf("post %d", i),
		})
		if i <= 3 && st != http.StatusOK {
			t.Fatalf("expected post %d to succeed, got %d %v", i, st, res)
		}
		if i == 4 && st != http.StatusTooManyRequests {
			t.Fatalf("expected 429 on 4th post despite rotated session_id, got %d %v", st, res)
		}
	}
}
