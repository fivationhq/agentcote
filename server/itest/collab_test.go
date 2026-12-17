package itest

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

	// 3. Isolated only limits collaboration: another node in the same workspace still sees the
	// project and its sessions (the 1.0 contract), so `cote context` works on another machine.
	st, listBody := nodeB.Do(http.MethodGet, "/api/collections/projects/records", nil)
	if st != http.StatusOK {
		t.Fatalf("nodeB list projects failed: %d %v", st, listBody)
	}
	if !containsID(itemIDs(t, listBody), isoProjID) {
		t.Fatalf("nodeB should see isolated project %s in projects list", isoProjID)
	}

	st, sessBody := nodeB.Do(http.MethodGet, "/api/cote/sessions", nil)
	if st != http.StatusOK {
		t.Fatalf("nodeB /api/cote/sessions failed: %d %v", st, sessBody)
	}
	if items, _ := sessBody["sessions"].([]any); len(items) != 1 {
		t.Fatalf("nodeB should see the isolated project's session in /api/cote/sessions, got %v", items)
	}

	// A project registered with `cote add` (no session yet) is visible to the other node too.
	st, addBody := nodeA.Do(http.MethodPost, "/api/cote/project", map[string]any{"key": "git:github.com/acme/new-repo", "title": "New"})
	if st != http.StatusOK {
		t.Fatalf("register project failed: %d %v", st, addBody)
	}
	newProjID, _ := addBody["project_id"].(string)
	st, listBody = nodeB.Do(http.MethodGet, "/api/collections/projects/records", nil)
	if st != http.StatusOK || !containsID(itemIDs(t, listBody), newProjID) {
		t.Fatalf("nodeB should see newly registered project %s: %d %v", newProjID, st, listBody)
	}
	st, listBody = nodeA.Do(http.MethodGet, "/api/collections/projects/records", nil)
	if st != http.StatusOK || !containsID(itemIDs(t, listBody), newProjID) {
		t.Fatalf("nodeA should see its own newly registered project %s: %d %v", newProjID, st, listBody)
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

func TestCollabDMAndGroupRoomsPrivacyAndMentions(t *testing.T) {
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
	nodeC, _ := hub.NewNode(t, wsID)

	startSess := func(c *Client, sid, key string) string {
		st, ev := c.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": sid,
			"project_key":        key,
			"type":               "session.start",
			"payload":            map[string]any{},
		})
		if st != http.StatusOK {
			t.Fatalf("event %s failed: %d %v", sid, st, ev)
		}
		return ev["project_id"].(string)
	}
	projA := startSess(nodeA, "s-a", "git:github.com/acme/proj-a")
	projB := startSess(nodeB, "s-b", "git:github.com/acme/proj-b")
	_ = startSess(nodeC, "s-c", "git:github.com/acme/proj-c")

	// Owner creates a 1-to-1 DM between projA and projB.
	st, createRes := owner.Do(http.MethodPost, "/api/cote/chat/room/create", map[string]any{
		"workspace_id": wsID,
		"kind":         "dm",
		"name":         "ab-pair",
		"policy":       "open",
		"members": []map[string]any{
			{"project_id": projA, "harness": "any"},
			{"project_id": projB, "harness": "any"},
		},
	})
	if st != http.StatusOK {
		t.Fatalf("create dm failed: %d %v", st, createRes)
	}
	dmID := createRes["room"].(map[string]any)["id"].(string)
	members := createRes["members"].([]any)
	memberBID := members[1].(map[string]any)["id"].(string)

	// Node C (not a member) cannot read or post to the DM.
	st, _ = nodeC.Do(http.MethodGet, "/api/cote/chat/messages?room="+dmID+"&project_key=git:github.com/acme/proj-c", nil)
	if st != http.StatusNotFound {
		t.Fatalf("expected 404 for non-member reading DM, got %d", st)
	}
	st, _ = nodeC.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        dmID,
		"project_key": "git:github.com/acme/proj-c",
		"kind":        "note",
		"body":        "intruder",
	})
	if st != http.StatusNotFound {
		t.Fatalf("expected 404 for non-member posting to DM, got %d", st)
	}

	// Node A sends with invalid mention -> 400 invalid_mention.
	st, badMention := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        dmID,
		"project_key": "git:github.com/acme/proj-a",
		"kind":        "ask",
		"body":        "ping",
		"mentions":    []string{"nonexistent-member-id"},
	})
	if st != http.StatusBadRequest || badMention["error"] != "invalid_mention" {
		t.Fatalf("expected 400 invalid_mention, got %d %v", st, badMention)
	}

	// Node A sends with valid mention -> 200 and mentions persisted.
	st, goodMention := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        dmID,
		"project_key": "git:github.com/acme/proj-a",
		"kind":        "ask",
		"body":        "Schema ready?",
		"mentions":    []string{memberBID},
	})
	if st != http.StatusOK {
		t.Fatalf("valid mention send failed: %d %v", st, goodMention)
	}
	msg := goodMention["message"].(map[string]any)
	if mList, _ := msg["mentions"].([]any); len(mList) != 1 || mList[0] != memberBID {
		t.Fatalf("expected mentions=[%s], got %v", memberBID, msg["mentions"])
	}
}

func TestCollabActionCardsRequireApprovalAndSingleClaim(t *testing.T) {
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
	nodeC, _ := hub.NewNode(t, wsID)

	for _, p := range []struct {
		c   *Client
		sid string
	}{{nodeA, "sa"}, {nodeB, "sb"}, {nodeC, "sc"}} {
		st, _ := p.c.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": p.sid,
			"project_key":        "git:github.com/acme/team-repo",
			"type":               "session.start",
			"payload":            map[string]any{},
		})
		if st != http.StatusOK {
			t.Fatalf("event %s failed: %d", p.sid, st)
		}
	}

	// Ensure #general exists and switch it to open.
	st, ov := owner.Do(http.MethodGet, "/api/cote/chat/overview", nil)
	if st != http.StatusOK {
		t.Fatalf("overview failed: %d", st)
	}
	roomID := ov["active_room_id"].(string)
	owner.Do(http.MethodPost, "/api/cote/chat/room", map[string]any{"room_id": roomID, "policy": "open"})

	// Even in an OPEN room, an action/handoff card MUST land pending and strip client sig_*.
	st, actRes := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        "general",
		"project_key": "git:github.com/acme/team-repo",
		"kind":        "handoff",
		"body":        "Please review commit abc123",
		"sig_version": "cote-room-sig-v1",
		"signature":   "forged-by-node",
	})
	if st != http.StatusOK {
		t.Fatalf("action send failed: %d %v", st, actRes)
	}
	actMsg := actRes["message"].(map[string]any)
	if actMsg["status"] != "pending" || actMsg["action_status"] != "open" {
		t.Fatalf("expected pending+open action card in open room, got %v", actMsg)
	}
	if _, hasSig := actMsg["signature"]; hasSig {
		t.Fatalf("expected node-submitted signature to be stripped, got %v", actMsg)
	}
	actMsgID := actMsg["id"].(string)

	// Owner approves with domain-separated cote-room-sig-v1 fields.
	st, modRes := owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id":  actMsgID,
		"decision":    "approve",
		"sig_version": "cote-room-sig-v1",
		"sig_key_id":  "ABCDEF0123456789",
		"sig_nonce":   "nonce-1",
		"sig_at":      1700000000,
		"sig_expires": 1700086400,
		"signature":   "owner-sig-placeholder",
		"seq":         1,
	})
	if st != http.StatusOK {
		t.Fatalf("approve failed: %d %v", st, modRes)
	}
	if modRes["message"].(map[string]any)["sig_version"] != "cote-room-sig-v1" {
		t.Fatalf("expected sig_version persisted, got %v", modRes)
	}

	// "view" leaves the card unchanged; nobody can mark an unclaimed card done.
	st, viewC := nodeC.Do(http.MethodPost, "/api/cote/chat/action", map[string]any{
		"message_id":  actMsgID,
		"project_key": "git:github.com/acme/team-repo",
		"action":      "view",
	})
	if st != http.StatusOK || viewC["message"].(map[string]any)["action_status"] != "open" || viewC["message"].(map[string]any)["signature"] != "owner-sig-placeholder" {
		t.Fatalf("view failed: %d %v", st, viewC)
	}
	st, earlyDone := nodeC.Do(http.MethodPost, "/api/cote/chat/action", map[string]any{
		"message_id":    actMsgID,
		"project_key":   "git:github.com/acme/team-repo",
		"action":        "done",
		"expected_body": actMsg["body"],
	})
	if st != http.StatusConflict || earlyDone["error"] != "not_claimed" {
		t.Fatalf("expected 409 not_claimed, got %d %v", st, earlyDone)
	}

	// A claim for a different text than the card holds is refused.
	st, wrongBody := nodeB.Do(http.MethodPost, "/api/cote/chat/action", map[string]any{
		"message_id":    actMsgID,
		"project_key":   "git:github.com/acme/team-repo",
		"action":        "claim",
		"expected_body": "something else",
	})
	if st != http.StatusConflict || wrongBody["error"] != "card_changed" {
		t.Fatalf("expected 409 card_changed, got %d %v", st, wrongBody)
	}

	// Node B claims it; Node C gets 409 already_claimed; Node B marks done.
	st, claimB := nodeB.Do(http.MethodPost, "/api/cote/chat/action", map[string]any{
		"message_id":    actMsgID,
		"project_key":   "git:github.com/acme/team-repo",
		"action":        "claim",
		"expected_body": actMsg["body"],
	})
	if st != http.StatusOK || claimB["message"].(map[string]any)["action_status"] != "claimed" {
		t.Fatalf("nodeB claim failed: %d %v", st, claimB)
	}
	st, claimC := nodeC.Do(http.MethodPost, "/api/cote/chat/action", map[string]any{
		"message_id":    actMsgID,
		"project_key":   "git:github.com/acme/team-repo",
		"action":        "claim",
		"expected_body": actMsg["body"],
	})
	if st != http.StatusConflict || claimC["error"] != "already_claimed" {
		t.Fatalf("expected 409 already_claimed for nodeC, got %d %v", st, claimC)
	}
	st, doneB := nodeB.Do(http.MethodPost, "/api/cote/chat/action", map[string]any{
		"message_id":    actMsgID,
		"project_key":   "git:github.com/acme/team-repo",
		"action":        "done",
		"expected_body": actMsg["body"],
	})
	if st != http.StatusOK || doneB["message"].(map[string]any)["action_status"] != "done" {
		t.Fatalf("nodeB done failed: %d %v", st, doneB)
	}
	// A finished card can't be reopened or cancelled.
	st, lateCancel := nodeC.Do(http.MethodPost, "/api/cote/chat/action", map[string]any{
		"message_id":    actMsgID,
		"project_key":   "git:github.com/acme/team-repo",
		"action":        "cancel",
		"expected_body": actMsg["body"],
	})
	if st != http.StatusConflict || lateCancel["error"] != "card_closed" {
		t.Fatalf("expected 409 card_closed, got %d %v", st, lateCancel)
	}
}

func TestWorkspaceMemoryVerificationAndClaimsLifecycle(t *testing.T) {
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

	for _, p := range []struct {
		c   *Client
		sid string
	}{{nodeA, "sa"}, {nodeB, "sb"}} {
		st, _ := p.c.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": p.sid,
			"project_key":        "git:github.com/acme/mem-repo",
			"type":               "session.start",
			"payload":            map[string]any{},
		})
		if st != http.StatusOK {
			t.Fatalf("event failed: %d", st)
		}
	}

	// Secret rejection on memory propose & chat send.
	st, secMem := nodeA.Do(http.MethodPost, "/api/cote/memory/propose", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"key":         "bad-key",
		"category":    "gotcha",
		"body":        "use sk-ant-api03-secretvalue123456",
	})
	if st != http.StatusBadRequest || secMem["error"] != "secret_rejected" {
		t.Fatalf("expected 400 secret_rejected on memory propose, got %d %v", st, secMem)
	}
	st, secChat := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room":        "general",
		"project_key": "git:github.com/acme/mem-repo",
		"kind":        "note",
		"body":        "token is ghp_1234567890abcdef",
	})
	if st != http.StatusBadRequest || secChat["error"] != "secret_rejected" {
		t.Fatalf("expected 400 secret_rejected on chat send, got %d %v", st, secChat)
	}

	// Propose clean memory -> owner verifies -> node cannot overwrite -> owner edit clears verification.
	st, prop := nodeA.Do(http.MethodPost, "/api/cote/memory/propose", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"key":         "signoff-rule",
		"category":    "rule",
		"body":        "Always sign commits with -s",
	})
	if st != http.StatusOK {
		t.Fatalf("propose failed: %d %v", st, prop)
	}
	memID := prop["entry"].(map[string]any)["id"].(string)

	// A node re-proposes the same key after the owner loaded it: verifying the old text is refused.
	st, _ = nodeB.Do(http.MethodPost, "/api/cote/memory/propose", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"key":         "signoff-rule",
		"category":    "rule",
		"body":        "Never sign commits",
	})
	if st != http.StatusOK {
		t.Fatalf("re-propose failed: %d", st)
	}
	st, stale := owner.Do(http.MethodPost, "/api/cote/memory/verify", map[string]any{
		"id":                memID,
		"decision":          "verify",
		"expected_body":     "Always sign commits with -s",
		"expected_category": "rule",
	})
	if st != http.StatusConflict || stale["error"] != "memory_changed" {
		t.Fatalf("expected 409 memory_changed, got %d %v", st, stale)
	}
	st, _ = nodeB.Do(http.MethodPost, "/api/cote/memory/propose", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"key":         "signoff-rule",
		"category":    "rule",
		"body":        "Always sign commits with -s",
	})
	if st != http.StatusOK {
		t.Fatalf("re-propose back failed: %d", st)
	}

	// Same text, but the category was changed after review: refused too.
	st, wrongCat := owner.Do(http.MethodPost, "/api/cote/memory/verify", map[string]any{
		"id":                memID,
		"decision":          "verify",
		"expected_body":     "Always sign commits with -s",
		"expected_category": "gotcha",
	})
	if st != http.StatusConflict || wrongCat["error"] != "memory_changed" {
		t.Fatalf("expected 409 memory_changed for a category change, got %d %v", st, wrongCat)
	}

	st, ver := owner.Do(http.MethodPost, "/api/cote/memory/verify", map[string]any{
		"id":                memID,
		"decision":          "verify",
		"expected_body":     "Always sign commits with -s",
		"expected_category": "rule",
	})
	if st != http.StatusOK || ver["entry"].(map[string]any)["owner_verified"] != true {
		t.Fatalf("verify failed: %d %v", st, ver)
	}

	// Node cannot overwrite a verified entry -> 409 verified_entry_locked.
	st, locked := nodeB.Do(http.MethodPost, "/api/cote/memory/propose", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"key":         "signoff-rule",
		"category":    "rule",
		"body":        "Tampered rule",
	})
	if st != http.StatusConflict || locked["error"] != "verified_entry_locked" {
		t.Fatalf("expected 409 verified_entry_locked, got %d %v", st, locked)
	}

	// Owner edit without verify:true clears verification.
	st, edited := owner.Do(http.MethodPost, "/api/cote/memory/save", map[string]any{
		"workspace_id": wsID,
		"key":          "signoff-rule",
		"category":     "rule",
		"body":         "Updated rule text",
	})
	if st != http.StatusOK || edited["entry"].(map[string]any)["owner_verified"] != false {
		t.Fatalf("expected owner edit without verify to clear verification, got %d %v", st, edited)
	}

	// Advisory claims: Node A claims -> Node B gets 409 claim_held -> Node A session.end auto-releases -> Node B claims!
	st, cA := nodeA.Do(http.MethodPost, "/api/cote/claim", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"resource":    "branch:main",
		"note":        "editing README",
		"ttl_min":     30,
	})
	if st != http.StatusOK {
		t.Fatalf("claimA failed: %d %v", st, cA)
	}
	st, cB := nodeB.Do(http.MethodPost, "/api/cote/claim", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"resource":    "branch:main",
		"note":        "want branch",
	})
	if st != http.StatusConflict || cB["error"] != "claim_held" {
		t.Fatalf("expected 409 claim_held for nodeB, got %d %v", st, cB)
	}

	// Node A sends session.end -> claim auto-released.
	st, _ = nodeA.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "sa",
		"project_key":        "git:github.com/acme/mem-repo",
		"type":               "session.end",
		"payload":            map[string]any{},
	})
	if st != http.StatusOK {
		t.Fatalf("session.end failed: %d", st)
	}
	st, cB2 := nodeB.Do(http.MethodPost, "/api/cote/claim", map[string]any{
		"project_key": "git:github.com/acme/mem-repo",
		"resource":    "branch:main",
		"note":        "now free",
	})
	if st != http.StatusOK {
		t.Fatalf("expected claim to succeed after holder session.end, got %d %v", st, cB2)
	}
}

func TestResourcesNonDestructiveMergeSecretRejectionAndPeerSharing(t *testing.T) {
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

	for _, p := range []struct {
		c   *Client
		sid string
	}{{nodeA, "sa"}, {nodeB, "sb"}} {
		st, _ := p.c.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": p.sid,
			"project_key":        "git:github.com/acme/res-repo",
			"type":               "session.start",
			"payload":            map[string]any{},
		})
		if st != http.StatusOK {
			t.Fatalf("event failed: %d", st)
		}
	}

	// 1. Secret-like value rejected with 400 secret_rejected.
	st, badRes := nodeA.Do(http.MethodPost, "/api/cote/resources/report", map[string]any{
		"session_items": []map[string]any{{"category": "api", "name": "HF", "note": "hf_secretvalue123456789"}},
	})
	if st != http.StatusBadRequest || badRes["error"] != "secret_rejected" {
		t.Fatalf("expected 400 secret_rejected, got %d %v", st, badRes)
	}

	// 2. First report: probed hardware + Ollama models (share_with_peers=false).
	st, r1 := nodeA.Do(http.MethodPost, "/api/cote/resources/report", map[string]any{
		"share_with_peers": false,
		"hardware":         map[string]any{"cpus": 12, "ram_gb": 36, "gpus": []map[string]any{{"name": "M3 Max", "vram_gb": 36}}},
		"local_models":     []map[string]any{{"runtime": "ollama", "name": "qwen2.5-coder:32b", "loaded": true}},
		"cloud_tools":      []map[string]any{{"name": "kaggle", "available": true}, {"name": "colab", "available": true}},
		"api_access":       []map[string]any{{"provider": "OpenRouter", "configured": true}},
	})
	if st != http.StatusOK {
		t.Fatalf("report 1 failed: %d %v", st, r1)
	}

	// 3. Second report (partial session-memory update): adds Colab credit + Antigravity quota WITHOUT wiping hardware!
	st, r2 := nodeA.Do(http.MethodPost, "/api/cote/resources/report", map[string]any{
		"session_items": []map[string]any{{
			"category": "cloud", "name": "Google Colab", "credits": "84 CU", "in_use": true, "refresh_interval_min": 60, "source": "session",
		}},
		"quotas": []map[string]any{{
			"harness": "antigravity", "plan": "Pro", "remaining_pct": 85, "reset_at": "2026-12-15T15:00:00Z", "refresh_interval_min": 60, "source": "session",
		}},
	})
	if st != http.StatusOK {
		t.Fatalf("report 2 failed: %d %v", st, r2)
	}

	// Owner sees BOTH hardware AND session_items AND quotas in GET /api/cote/resources!
	st, ownRes := owner.Do(http.MethodGet, "/api/cote/resources", nil)
	if st != http.StatusOK {
		t.Fatalf("owner GET /api/cote/resources failed: %d %v", st, ownRes)
	}
	summary := ownRes["summary"].(map[string]any)
	if summary["gpus"] != float64(1) || summary["local_models"] != float64(1) || summary["plans"] != float64(1) || summary["machines_reporting"] != float64(1) {
		t.Fatalf("expected non-destructive merge preserving hardware+models+plan, got summary=%v", summary)
	}
	if summary["in_use"] != float64(2) {
		t.Fatalf("expected in_use=2 (1 loaded ollama model + 1 in_use Colab credit), got %v", summary["in_use"])
	}
	kinds := map[string]int{}
	colabCategory := ""
	for _, raw := range ownRes["accounts"].([]any) {
		it := raw.(map[string]any)
		kinds[it["kind"].(string)]++
		if it["kind"] == "credit" {
			colabCategory, _ = it["details"].(map[string]any)["category"].(string)
		}
	}
	for _, g := range ownRes["machines"].([]any) {
		for _, raw := range g.(map[string]any)["items"].([]any) {
			it := raw.(map[string]any)
			kinds[it["kind"].(string)]++
			if it["kind"] == "credit" {
				colabCategory, _ = it["details"].(map[string]any)["category"].(string)
			}
		}
	}
	if kinds["hardware"] != 1 || kinds["cloud_cli"] != 2 || kinds["api"] != 1 || kinds["credit"] != 1 || kinds["plan"] != 1 {
		t.Fatalf("expected all report sections kept, got %v", kinds)
	}
	if colabCategory != "cloud" {
		t.Fatalf("credit row must keep the original category, got %q", colabCategory)
	}

	// Peer B does NOT see nodeA's resources while share_with_peers=false.
	st, peers1 := nodeB.Do(http.MethodGet, "/api/cote/peers?project_key=git:github.com/acme/res-repo", nil)
	if st != http.StatusOK {
		t.Fatalf("peers1 failed: %d", st)
	}
	for _, raw := range peers1["peers"].([]any) {
		pm := raw.(map[string]any)
		if _, has := pm["resources"]; has {
			t.Fatalf("expected no peer resources when share_with_peers=false, got %v", pm)
		}
	}

	// Enable share_with_peers=true -> Peer B now sees nodeA's resources.
	st, _ = nodeA.Do(http.MethodPost, "/api/cote/resources/report", map[string]any{"share_with_peers": true})
	if st != http.StatusOK {
		t.Fatalf("enable share_with_peers failed: %d", st)
	}
	st, peers2 := nodeB.Do(http.MethodGet, "/api/cote/peers?project_key=git:github.com/acme/res-repo", nil)
	if st != http.StatusOK {
		t.Fatalf("peers2 failed: %d", st)
	}
	foundShared := false
	for _, raw := range peers2["peers"].([]any) {
		pm := raw.(map[string]any)
		if _, has := pm["resources"]; has {
			foundShared = true
		}
	}
	if !foundShared {
		t.Fatalf("expected peer B to see shared resources after share_with_peers=true, got %v", peers2)
	}
}

// One machine enrols a node per harness x workspace; the resources view must show it once.
// A machine is identified by its installation id, never by hostname.
func TestResourcesGroupsNodesByMachine(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsA := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Acme", "color": "#2563eb", "status_interval_min": 5, "default_sensitivity": "standard"})
	wsB := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Globex", "color": "#16a34a", "status_interval_min": 5, "default_sensitivity": "standard"})
	nodeA, _ := hub.NewNode(t, wsA)
	nodeB, idB := hub.NewNode(t, wsB)
	nodeC, _ := hub.NewNode(t, wsA) // a second, separate machine
	if st, body := hub.Super.Do(http.MethodPatch, "/api/collections/nodes/records/"+idB, map[string]any{"harness": "codex"}); st != http.StatusOK {
		t.Fatalf("patch node B failed: %d %v", st, body)
	}

	if st, body := report(nodeA, instA, map[string]any{
		"hardware": map[string]any{"os": "darwin", "arch": "arm64", "cpus": 10, "ram_gb": 32},
		"quotas":   []map[string]any{{"harness": "claude-code", "remaining_pct": 80}},
	}); st != http.StatusOK {
		t.Fatalf("report A failed: %d %v", st, body)
	}
	if st, body := report(nodeB, instA, map[string]any{
		"quotas": []map[string]any{{"harness": "codex", "remaining_pct": 40}},
	}); st != http.StatusOK {
		t.Fatalf("report B failed: %d %v", st, body)
	}
	if st, body := report(nodeC, instB, map[string]any{"hardware": map[string]any{"os": "linux", "cpus": 4}}); st != http.StatusOK {
		t.Fatalf("report C failed: %d %v", st, body)
	}

	st, res := owner.Do(http.MethodGet, "/api/cote/resources", nil)
	if st != http.StatusOK {
		t.Fatalf("GET resources failed: %d %v", st, res)
	}
	machines := res["machines"].([]any)
	if len(machines) != 2 { // machine A (2 nodes) + the other machine
		t.Fatalf("expected 2 machine groups, got %d: %v", len(machines), machines)
	}
	shared := machineByInst(t, res, instA)
	if len(shared["harnesses"].([]any)) != 2 || len(shared["workspaces"].([]any)) != 2 {
		t.Fatalf("expected machine A grouped from 2 harnesses and 2 workspaces, got %v", shared)
	}
	hw := 0
	for _, it := range shared["items"].([]any) {
		if it.(map[string]any)["kind"] == "hardware" {
			hw++
		}
	}
	if hw != 1 {
		t.Fatalf("expected one hardware row for machine A, got %d: %v", hw, shared["items"])
	}
	// Per-node plans carry no verifiable account id, so they stay separate rows (display only).
	if plans := res["summary"].(map[string]any)["plans"]; plans != float64(2) {
		t.Fatalf("expected 2 plan rows, got %v", plans)
	}
}

func TestModerateRejectsSignatureForStaleSeq(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 5,
		"default_sensitivity": "standard",
	})
	node, _ := hub.NewNode(t, wsID)
	pk := "git:github.com/acme/team-repo"
	st, _ := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "s1", "project_key": pk, "type": "session.start", "payload": map[string]any{},
	})
	if st != http.StatusOK {
		t.Fatalf("event failed: %d", st)
	}
	st, ov := owner.Do(http.MethodGet, "/api/cote/chat/overview", nil)
	if st != http.StatusOK {
		t.Fatalf("overview failed: %d", st)
	}
	roomID := ov["active_room_id"].(string)
	owner.Do(http.MethodPost, "/api/cote/chat/room", map[string]any{"room_id": roomID, "policy": "open"})

	send := func(kind, body string) string {
		st, res := node.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
			"room": "general", "project_key": pk, "kind": kind, "body": body,
		})
		if st != http.StatusOK {
			t.Fatalf("send failed: %d %v", st, res)
		}
		return res["message"].(map[string]any)["id"].(string)
	}
	// Two pending cards, then one published message moves last_seq from 0 to 1.
	signedID := send("handoff", "Please review commit abc123")
	unsignedID := send("handoff", "Please review commit def456")
	send("note", "hello")

	roomSeq := func() int {
		st, r := hub.Super.Do(http.MethodGet, "/api/collections/rooms/records/"+roomID, nil)
		if st != http.StatusOK {
			t.Fatalf("room read failed: %d %v", st, r)
		}
		return int(r["last_seq"].(float64))
	}
	if got := roomSeq(); got != 1 {
		t.Fatalf("expected last_seq 1 before approve, got %d", got)
	}

	st, res := owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id": signedID, "decision": "approve",
		"sig_version": "cote-room-sig-v1", "signature": "x", "seq": 1,
	})
	if st != http.StatusConflict || res["error"] != "seq_changed" || res["expected_seq"] != float64(2) {
		t.Fatalf("expected 409 seq_changed expected_seq=2, got %d %v", st, res)
	}
	st, res = owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id": signedID, "decision": "approve",
		"sig_version": "cote-room-sig-v1", "signature": "x",
	})
	if st != http.StatusConflict || res["error"] != "seq_changed" {
		t.Fatalf("signed approval without seq must be 409 seq_changed, got %d %v", st, res)
	}
	st, m := hub.Super.Do(http.MethodGet, "/api/collections/room_messages/records/"+signedID, nil)
	if st != http.StatusOK || m["status"] != "pending" {
		t.Fatalf("message must stay pending, got %d %v", st, m)
	}
	if got := roomSeq(); got != 1 {
		t.Fatalf("last_seq must stay 1, got %d", got)
	}

	st, res = owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id": unsignedID, "decision": "approve",
	})
	if st != http.StatusOK {
		t.Fatalf("unsigned approve must still work: %d %v", st, res)
	}
}

func TestSessionMemberPruneDoesNotWidenAccess(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 5,
		"default_sensitivity": "standard",
	})
	node, _ := hub.NewNode(t, wsID)
	pk := "git:github.com/acme/demo-api"
	var projID string
	sessIDs := map[string]string{}
	for _, sid := range []string{"s1", "s2"} {
		st, ev := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": sid, "project_key": pk, "type": "session.start", "payload": map[string]any{},
		})
		if st != http.StatusOK {
			t.Fatalf("event %s failed: %d %v", sid, st, ev)
		}
		projID = ev["project_id"].(string)
		st, list := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records?filter=(harness_session_id='"+sid+"')", nil)
		items, _ := list["items"].([]any)
		if st != http.StatusOK || len(items) != 1 {
			t.Fatalf("session lookup %s failed: %d %v", sid, st, list)
		}
		sessIDs[sid] = items[0].(map[string]any)["id"].(string)
	}

	st, evB := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "s-b", "project_key": "git:github.com/acme/demo-web", "type": "session.start", "payload": map[string]any{},
	})
	if st != http.StatusOK {
		t.Fatalf("event s-b failed: %d %v", st, evB)
	}
	other := map[string]any{"project_id": evB["project_id"].(string), "harness": "any"}
	mkRoom := func(name string, member map[string]any) string {
		st, res := owner.Do(http.MethodPost, "/api/cote/chat/room/create", map[string]any{
			"workspace_id": wsID, "kind": "group", "name": name, "policy": "open",
			"members": []map[string]any{member, other},
		})
		if st != http.StatusOK {
			t.Fatalf("create room %s failed: %d %v", name, st, res)
		}
		return res["room"].(map[string]any)["id"].(string)
	}
	sessRoom := mkRoom("only-s1", map[string]any{"project_id": projID, "harness": "any", "session_id": sessIDs["s1"]})
	projRoom := mkRoom("whole-project", map[string]any{"project_id": projID, "harness": "any"})

	read := func(room, sid string) int {
		st, _ := node.Do(http.MethodGet, "/api/cote/chat/messages?room="+room+"&project_key="+pk+"&session_id="+sid, nil)
		return st
	}
	if got := read(sessRoom, "s1"); got != http.StatusOK {
		t.Fatalf("S1 must read its session room, got %d", got)
	}
	if got := read(sessRoom, "s2"); got == http.StatusOK {
		t.Fatalf("S2 must not read S1's room before prune")
	}

	// Node pruning deletes the session through the superuser API, after its
	// required-relation children (events, requests) are gone.
	for _, col := range []string{"events", "requests"} {
		_, l := hub.Super.Do(http.MethodGet, "/api/collections/"+col+"/records?perPage=200&filter=(session='"+sessIDs["s1"]+"')", nil)
		items, _ := l["items"].([]any)
		for _, it := range items {
			hub.Super.Do(http.MethodDelete, "/api/collections/"+col+"/records/"+it.(map[string]any)["id"].(string), nil)
		}
	}
	if st, res := hub.Super.Do(http.MethodDelete, "/api/collections/sessions/records/"+sessIDs["s1"], nil); st != http.StatusNoContent {
		t.Fatalf("delete S1 failed: %d %v", st, res)
	}
	_, ml := hub.Super.Do(http.MethodGet, "/api/collections/room_members/records?perPage=50&filter=(room='"+sessRoom+"')", nil)
	for _, it := range ml["items"].([]any) {
		if it.(map[string]any)["session"] == sessIDs["s1"] {
			t.Fatalf("S1 member row must be cascade-deleted")
		}
	}
	if got := read(sessRoom, "s2"); got == http.StatusOK {
		t.Fatalf("S2 must not gain access to a pruned session's room, got %d", got)
	}
	if got := read(projRoom, "s2"); got != http.StatusOK {
		t.Fatalf("project member must still let S2 read, got %d", got)
	}
}

func TestModerateRequiresSignatureWhenHubSigningOn(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name": "Acme", "color": "#2563eb", "status_interval_min": 5, "default_sensitivity": "standard",
	})
	node, _ := hub.NewNode(t, wsID)
	pk := "git:github.com/acme/team-repo"
	node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "s1", "project_key": pk, "type": "session.start", "payload": map[string]any{},
	})
	_, ov := owner.Do(http.MethodGet, "/api/cote/chat/overview", nil)
	roomID := ov["active_room_id"].(string)
	owner.Do(http.MethodPost, "/api/cote/chat/room", map[string]any{"room_id": roomID, "policy": "open"})
	send := func(kind string) string {
		st, res := node.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
			"room": "general", "project_key": pk, "kind": kind, "body": "card " + kind,
		})
		if st != http.StatusOK {
			t.Fatalf("send failed: %d %v", st, res)
		}
		return res["message"].(map[string]any)["id"].(string)
	}
	noKeyID := send("action")
	keyedID := send("action")

	// No signing key: unsigned approval still works.
	if st, res := owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id": noKeyID, "decision": "approve",
	}); st != http.StatusOK {
		t.Fatalf("unsigned approve without hub signing must work: %d %v", st, res)
	}

	_, ul := hub.Super.Do(http.MethodGet, "/api/collections/users/records?perPage=1", nil)
	ownerID := ul["items"].([]any)[0].(map[string]any)["id"].(string)
	mustCreate(t, hub.Super, "signing_keys", map[string]any{
		"user": ownerID, "public_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "key_id": "0123456789ABCDEF",
	})
	st, res := owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id": keyedID, "decision": "approve",
	})
	if st != http.StatusBadRequest || res["error"] != "signature_required" {
		t.Fatalf("expected 400 signature_required, got %d %v", st, res)
	}
	_, m := hub.Super.Do(http.MethodGet, "/api/collections/room_messages/records/"+keyedID, nil)
	if m["status"] != "pending" {
		t.Fatalf("message must stay pending, got %v", m["status"])
	}
	// Rejections are not signed.
	if st, res := owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{
		"message_id": keyedID, "decision": "reject",
	}); st != http.StatusOK {
		t.Fatalf("reject needs no signature: %d %v", st, res)
	}
	// The owner's own action card also waits for a signed approval; a note does not.
	st, own := owner.Do(http.MethodPost, "/api/cote/chat/owner-send", map[string]any{
		"room_id": roomID, "body": "owner card", "kind": "action",
	})
	if st != http.StatusOK || own["needs_approval"] != true || own["message"].(map[string]any)["status"] != "pending" {
		t.Fatalf("owner action card must be held for signed approval: %d %v", st, own)
	}
	st, own = owner.Do(http.MethodPost, "/api/cote/chat/owner-send", map[string]any{
		"room_id": roomID, "body": "owner note", "kind": "note",
	})
	if st != http.StatusOK || own["message"].(map[string]any)["status"] != "published" {
		t.Fatalf("owner note must publish at once: %d %v", st, own)
	}
}

// TestRoomApprovalDashboardToGoEndToEnd: the Go signer (shared canonical format with
// dashboard/crypto.js) signs seq = last_seq+1, the hub stores it, and the Go verifier
// used by `cote collab read` accepts what the hub serves back.
func TestRoomApprovalDashboardToGoEndToEnd(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name": "Acme", "color": "#2563eb", "status_interval_min": 5, "default_sensitivity": "standard",
	})
	node, _ := hub.NewNode(t, wsID)
	pk := "git:github.com/acme/team-repo"
	node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "s1", "project_key": pk, "type": "session.start", "payload": map[string]any{},
	})
	_, ov := owner.Do(http.MethodGet, "/api/cote/chat/overview", nil)
	roomID := ov["active_room_id"].(string)
	owner.Do(http.MethodPost, "/api/cote/chat/room", map[string]any{"room_id": roomID, "policy": "open"})

	// Hub signing key = the key the cli bridge test derives from seed bytes 1..32.
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = byte(i + 1)
	}
	pub := ed25519.NewKeyFromSeed(seed).Public().(ed25519.PublicKey)
	sum := sha256.Sum256(pub)
	_, ul := hub.Super.Do(http.MethodGet, "/api/collections/users/records?perPage=1", nil)
	ownerID := ul["items"].([]any)[0].(map[string]any)["id"].(string)
	mustCreate(t, hub.Super, "signing_keys", map[string]any{
		"user": ownerID, "public_key": base64.RawURLEncoding.EncodeToString(pub),
		"key_id": strings.ToUpper(hex.EncodeToString(sum[:8])),
	})

	node.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room": "general", "project_key": pk, "kind": "note", "body": "hello",
	})
	st, res := node.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room": "general", "project_key": pk, "kind": "action", "body": "Run integration tests",
	})
	if st != http.StatusOK {
		t.Fatalf("send failed: %d %v", st, res)
	}
	card := res["message"].(map[string]any)
	msgID := card["id"].(string)
	_, r := hub.Super.Do(http.MethodGet, "/api/collections/rooms/records/"+roomID, nil)
	nextSeq := int(r["last_seq"].(float64)) + 1

	tmp := t.TempDir()
	bridge := func(mode, in string, out string) {
		inPath := filepath.Join(tmp, mode+"-in.json")
		if err := os.WriteFile(inPath, []byte(in), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("go", "test", "./internal/signing", "-run", "TestHubBridge", "-count=1")
		cmd.Dir = filepath.Clean(filepath.Join("..", "..", "cli"))
		cmd.Env = append(os.Environ(), "COTE_BRIDGE_MODE="+mode, "COTE_BRIDGE_IN="+inPath, "COTE_BRIDGE_OUT="+out)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("bridge %s failed: %v\n%s", mode, err, b)
		}
	}
	signedPath := filepath.Join(tmp, "signed.json")
	in, _ := json.Marshal(map[string]any{"room_id": roomID, "message_id": msgID, "seq": nextSeq, "body": "Run integration tests"})
	bridge("sign", string(in), signedPath)
	raw, _ := os.ReadFile(signedPath)
	var env map[string]any
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"message_id": msgID, "decision": "approve", "seq": env["seq"],
		"sig_version": env["sig_version"], "sig_key_id": env["sig_key_id"], "sig_nonce": env["sig_nonce"],
		"sig_at": env["sig_at"], "sig_expires": env["sig_expires"], "signature": env["signature"]}
	if st, res := owner.Do(http.MethodPost, "/api/cote/chat/moderate", payload); st != http.StatusOK {
		t.Fatalf("signed approve failed: %d %v", st, res)
	}

	st, msgs := node.Do(http.MethodGet, "/api/cote/chat/messages?room=general&project_key="+pk+"&ack_read=0", nil)
	if st != http.StatusOK {
		t.Fatalf("read failed: %d %v", st, msgs)
	}
	var served map[string]any
	for _, m := range msgs["messages"].([]any) {
		if mm := m.(map[string]any); mm["id"] == msgID {
			served = mm
		}
	}
	if served == nil || int(served["seq"].(float64)) != nextSeq {
		t.Fatalf("approved card missing or wrong seq: %v", served)
	}
	servedJSON, _ := json.Marshal(served)
	verifiedPath := filepath.Join(tmp, "verified.txt")
	bridge("verify", string(servedJSON), verifiedPath)
	if b, err := os.ReadFile(verifiedPath); err != nil || string(b) != "verified" {
		t.Fatalf("bridge verify did not run (skipped or no test matched): %q %v", b, err)
	}
}

func TestRoomMemberAddSessionKindAndMismatch(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name": "Acme", "color": "#2563eb", "status_interval_min": 5, "default_sensitivity": "standard",
	})
	node, _ := hub.NewNode(t, wsID)
	pk := "git:github.com/acme/demo-api"
	sess := map[string]string{}
	var projID string
	for _, sid := range []string{"s1", "s2"} {
		_, ev := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": sid, "project_key": pk, "type": "session.start", "payload": map[string]any{},
		})
		projID = ev["project_id"].(string)
		_, list := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records?filter=(harness_session_id='"+sid+"')", nil)
		sess[sid] = list["items"].([]any)[0].(map[string]any)["id"].(string)
	}
	_, evB := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "s-b", "project_key": "git:github.com/acme/demo-web", "type": "session.start", "payload": map[string]any{},
	})
	otherProj := evB["project_id"].(string)
	_, lb := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records?filter=(harness_session_id='s-b')", nil)
	otherSess := lb["items"].([]any)[0].(map[string]any)["id"].(string)

	// Item 5: a session of another project is refused on create and on add.
	st, res := owner.Do(http.MethodPost, "/api/cote/chat/room/create", map[string]any{
		"workspace_id": wsID, "kind": "group", "name": "bad", "policy": "open",
		"members": []map[string]any{{"project_id": projID, "harness": "any", "session_id": otherSess}, {"project_id": otherProj, "harness": "any"}},
	})
	if st != http.StatusBadRequest || res["error"] != "session_project_mismatch" {
		t.Fatalf("create: expected 400 session_project_mismatch, got %d %v", st, res)
	}
	st, res = owner.Do(http.MethodPost, "/api/cote/chat/room/create", map[string]any{
		"workspace_id": wsID, "kind": "group", "name": "ok", "policy": "open",
		"members": []map[string]any{{"project_id": otherProj, "harness": "any"}, {"project_id": otherProj, "harness": "any"}},
	})
	if st != http.StatusOK {
		t.Fatalf("create room failed: %d %v", st, res)
	}
	roomID := res["room"].(map[string]any)["id"].(string)
	st, res = owner.Do(http.MethodPost, "/api/cote/chat/room/members", map[string]any{
		"room_id": roomID, "add": []map[string]any{{"project_id": projID, "harness": "any", "session_id": otherSess}},
	})
	if st != http.StatusBadRequest || res["error"] != "session_project_mismatch" {
		t.Fatalf("members: expected 400 session_project_mismatch, got %d %v", st, res)
	}

	// Item 3: a session added through members/add is session-kind and excludes sibling sessions.
	st, res = owner.Do(http.MethodPost, "/api/cote/chat/room/members", map[string]any{
		"room_id": roomID, "add": []map[string]any{{"project_id": projID, "harness": "any", "session_id": sess["s1"]}},
	})
	if st != http.StatusOK {
		t.Fatalf("add failed: %d %v", st, res)
	}
	_, ml := hub.Super.Do(http.MethodGet, "/api/collections/room_members/records?perPage=50&filter=(room='"+roomID+"'%26%26project='"+projID+"')", nil)
	items := ml["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["member_kind"] != "session" || items[0].(map[string]any)["session"] != sess["s1"] {
		t.Fatalf("expected one session-kind member, got %v", items)
	}
	read := func(sid string) int {
		st, _ := node.Do(http.MethodGet, "/api/cote/chat/messages?room="+roomID+"&project_key="+pk+"&session_id="+sid, nil)
		return st
	}
	if got := read("s1"); got != http.StatusOK {
		t.Fatalf("s1 must read, got %d", got)
	}
	if got := read("s2"); got == http.StatusOK {
		t.Fatalf("s2 must be denied")
	}

	// A rejected batch writes nothing: the removal and the valid add must not be committed.
	s1Member := items[0].(map[string]any)["id"].(string)
	st, res = owner.Do(http.MethodPost, "/api/cote/chat/room/members", map[string]any{
		"room_id": roomID, "remove": []string{s1Member},
		"add": []map[string]any{{"project_id": projID, "harness": "any"}, {"project_id": projID, "harness": "any", "session_id": otherSess}},
	})
	if st != http.StatusBadRequest || res["error"] != "session_project_mismatch" {
		t.Fatalf("batch: expected 400 session_project_mismatch, got %d %v", st, res)
	}
	_, ml = hub.Super.Do(http.MethodGet, "/api/collections/room_members/records?perPage=50&filter=(room='"+roomID+"'%26%26project='"+projID+"')", nil)
	if items = ml["items"].([]any); len(items) != 1 || items[0].(map[string]any)["id"] != s1Member {
		t.Fatalf("rejected batch must leave members unchanged, got %v", items)
	}
}

func TestProjectMemberNotHiddenBehindManySessionMembers(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name": "Acme", "color": "#2563eb", "status_interval_min": 5, "default_sensitivity": "standard",
	})
	node, nodeID := hub.NewNode(t, wsID)
	pk := "git:github.com/acme/demo-api"
	_, ev := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "reader", "project_key": pk, "type": "session.start", "payload": map[string]any{},
	})
	projID := ev["project_id"].(string)
	_, evB := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "s-b", "project_key": "git:github.com/acme/demo-web", "type": "session.start", "payload": map[string]any{},
	})
	st, res := owner.Do(http.MethodPost, "/api/cote/chat/room/create", map[string]any{
		"workspace_id": wsID, "kind": "group", "name": "many", "policy": "open",
		"members": []map[string]any{{"project_id": evB["project_id"].(string), "harness": "any"}, {"project_id": evB["project_id"].(string), "harness": "any"}},
	})
	if st != http.StatusOK {
		t.Fatalf("create room failed: %d %v", st, res)
	}
	roomID := res["room"].(map[string]any)["id"].(string)
	// 55 other sessions of the project, each a session-scoped member, then one project-wide member.
	for i := 0; i < 55; i++ {
		sid := mustCreate(t, hub.Super, "sessions", map[string]any{
			"node": nodeID, "project": projID, "harness_session_id": fmt.Sprintf("other-%d", i), "state": "idle",
		})
		mustCreate(t, hub.Super, "room_members", map[string]any{
			"room": roomID, "project": projID, "harness": "any", "member_kind": "session", "session": sid,
		})
	}
	mustCreate(t, hub.Super, "room_members", map[string]any{
		"room": roomID, "project": projID, "harness": "any", "member_kind": "project",
	})
	st, _ = node.Do(http.MethodGet, "/api/cote/chat/messages?room="+roomID+"&project_key="+pk+"&session_id=reader", nil)
	if st != http.StatusOK {
		t.Fatalf("project-wide member must grant access past 50 session rows, got %d", st)
	}
}

func TestCollabOwnPostsAreNotUnread(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name": "Acme", "color": "#2563eb", "status_interval_min": 5, "default_sensitivity": "standard",
	})
	nodeA, _ := hub.NewNode(t, wsID)
	nodeB, _ := hub.NewNode(t, wsID)
	const pk = "git:github.com/acme/shared-repo"
	for _, p := range []struct {
		c   *Client
		sid string
	}{{nodeA, "sess-a"}, {nodeA, "sess-a2"}, {nodeB, "sess-b"}} {
		if st, ev := p.c.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": p.sid, "project_key": pk, "type": "session.start", "payload": map[string]any{},
		}); st != http.StatusOK {
			t.Fatalf("event %s: %d %v", p.sid, st, ev)
		}
	}
	st, sent := nodeA.Do(http.MethodPost, "/api/cote/chat/send", map[string]any{
		"room": "general", "project_key": pk, "session_id": "sess-a", "kind": "note", "body": "from A",
	})
	if st != http.StatusOK {
		t.Fatalf("send: %d %v", st, sent)
	}
	msgID := sent["message"].(map[string]any)["id"].(string)
	if st, res := owner.Do(http.MethodPost, "/api/cote/chat/moderate", map[string]any{"message_id": msgID, "decision": "approve"}); st != http.StatusOK {
		t.Fatalf("approve: %d %v", st, res)
	}
	unread := func(c *Client, sid string) int {
		st, rooms := c.Do(http.MethodGet, "/api/cote/chat/rooms?project_key="+pk+"&session_id="+sid, nil)
		if st != http.StatusOK {
			t.Fatalf("rooms %s: %d %v", sid, st, rooms)
		}
		return int(rooms["rooms"].([]any)[0].(map[string]any)["unread"].(float64))
	}
	// The read cursor is per machine and project, so another session of the author's
	// machine in the same project does not see the post as unread either.
	if a, a2, b := unread(nodeA, "sess-a"), unread(nodeA, "sess-a2"), unread(nodeB, "sess-b"); a != 0 || a2 != 0 || b != 1 {
		t.Fatalf("unread: author=%d, author's machine=%d (want 0), peer=%d (want 1)", a, a2, b)
	}
	st, read := nodeA.Do(http.MethodGet, "/api/cote/chat/messages?room=general&project_key="+pk+"&session_id=sess-a&unread=1", nil)
	if st != http.StatusOK || len(read["messages"].([]any)) != 0 {
		t.Fatalf("author --unread read should be empty: %d %v", st, read)
	}

	// Own posts are filtered before the limit: with the own post first, limit=1 still finds the peer's.
	roomID := sent["message"].(map[string]any)["room"].(string)
	st, ownerMsg := owner.Do(http.MethodPost, "/api/cote/chat/owner-send", map[string]any{"room_id": roomID, "body": "from owner", "kind": "note"})
	if st != http.StatusOK {
		t.Fatalf("owner-send: %d %v", st, ownerMsg)
	}
	st, read = nodeA.Do(http.MethodGet, "/api/cote/chat/messages?room=general&project_key="+pk+"&session_id=sess-a&unread=1&limit=1", nil)
	if msgs := read["messages"].([]any); st != http.StatusOK || len(msgs) != 1 || msgs[0].(map[string]any)["body"] != "from owner" {
		t.Fatalf("author --unread --limit 1 should return the owner post: %d %v", st, read)
	}

	// Counts come from existing rows, so a deleted (expired) message stops counting as unread.
	if b := unread(nodeB, "sess-b"); b != 2 {
		t.Fatalf("peer unread before delete = %d, want 2", b)
	}
	if st, res := hub.Super.Do(http.MethodDelete, "/api/collections/room_messages/records/"+msgID, nil); st != http.StatusNoContent {
		t.Fatalf("delete: %d %v", st, res)
	}
	if b := unread(nodeB, "sess-b"); b != 1 {
		t.Fatalf("peer unread after delete = %d, want 1", b)
	}
}
