package itest

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTurnErrorIsNotWorking(t *testing.T) {
	r := newConsoleRig(t)
	sess, _, req := r.ask("s-1", demoAPI, "permission.request", "Bash go test")
	r.event("s-1", demoAPI, "error", map[string]any{"text": "rate_limit"})
	r.wantState(sess, "idle")
	if got := r.requestStatus(req); got != "closed" {
		t.Errorf("request is %s", got)
	}
}

func TestPermissionDone(t *testing.T) {
	r := newConsoleRig(t)
	done := map[string]any{"permission_done": true}

	sess, _, req := r.ask("s-1", demoAPI, "permission.request", "Bash go test")
	r.event("s-1", demoAPI, "heartbeat", nil)
	r.wantState(sess, "needs_you")
	r.event("s-1", demoAPI, "heartbeat", done)
	r.wantState(sess, "working")
	if got := r.requestStatus(req); got != "closed" {
		t.Errorf("permission request is %s", got)
	}

	// A question asked by another agent of the same session is still open.
	sess, _, perm := r.ask("s-2", demoAPI, "permission.request", "Bash go vet")
	_, _, question := r.ask("s-2", demoAPI, "question", "Which one?")
	r.event("s-2", demoAPI, "heartbeat", done)
	r.wantState(sess, "needs_you")
	if p, q := r.requestStatus(perm), r.requestStatus(question); p != "closed" || q != "open" {
		t.Errorf("permission %s, question %s", p, q)
	}

	// Late news doesn't wake a session whose turn has ended.
	r.event("s-2", demoAPI, "turn.end", nil)
	r.event("s-2", demoAPI, "heartbeat", done)
	r.wantState(sess, "idle")
}

func TestTurnEndWithAWaitingAgent(t *testing.T) {
	r := newConsoleRig(t)
	waiting := map[string]any{"agents_waiting": true}
	sess, _, perm := r.ask("s-1", demoAPI, "permission.request", "Bash go test")
	_, _, question := r.ask("s-1", demoAPI, "question", "Which one?")
	r.event("s-1", demoAPI, "turn.end", waiting)
	r.wantState(sess, "needs_you")
	if p, q := r.requestStatus(perm), r.requestStatus(question); p != "open" || q != "closed" {
		t.Errorf("permission %s, question %s", p, q)
	}
	r.event("s-1", demoAPI, "status", nil) // closes what is open
	r.event("s-1", demoAPI, "turn.end", waiting)
	r.wantState(sess, "idle")
}

// An event that waited on the machine arrives after the hub came back.
func TestHeldEvents(t *testing.T) {
	r := newConsoleRig(t)
	held := func(sid, typ string, ms int, payload map[string]any) map[string]any {
		t.Helper()
		if payload == nil {
			payload = map[string]any{}
		}
		st, body := r.node.Do(http.MethodPost, "/api/cote/event", map[string]any{
			"harness_session_id": sid, "project_key": demoAPI, "type": typ, "payload": payload, "held_ms": ms,
		})
		if st != http.StatusOK {
			t.Fatalf("%s: %d %v", typ, st, body)
		}
		return body
	}
	question := map[string]any{"text": "Which one?"}

	// The normal case: nothing newer has arrived, only a sign of life.
	sess := r.event("s-1", demoAPI, "session.start", nil)["session_id"].(string)
	r.age(sess, 10*time.Minute)
	r.event("s-1", demoAPI, "heartbeat", nil)
	held("s-1", "session.end", 60_000, nil)
	r.wantState(sess, "ended")

	// Something newer has arrived: the session ended.
	sess = r.event("s-2", demoAPI, "session.end", nil)["session_id"].(string)
	if body := held("s-2", "question", 60_000, question); body["ignored"] != true {
		t.Errorf("an outdated question was accepted: %v", body)
	}
	r.wantState(sess, "ended")

	// The hub had stored the question, but its reply was lost.
	sess, _, _ = r.ask("s-3", demoAPI, "question", "Which one?")
	r.age(sess, time.Minute)
	held("s-3", "question", 61_000, question)
	if n := len(r.list("requests", `session="`+sess+`"`)); n != 1 {
		t.Errorf("%d questions, want 1", n)
	}

	// The same with questions so long that the hub stored only their start, whatever order it read the fields in.
	long := map[string]any{"text": strings.Repeat("問", 1500), "options": []string{"a", "b"}, "cwd": "/demo", "tool": "AskUserQuestion"}
	for i := range 8 {
		sid := fmt.Sprintf("s-long-%d", i)
		sess = r.event(sid, demoAPI, "question", long)["session_id"].(string)
		r.age(sess, time.Minute)
		held(sid, "question", 61_000, long)
		if n := len(r.list("requests", `session="`+sess+`"`)); n != 1 {
			t.Errorf("%s: %d questions, want 1", sid, n)
		}
	}

	// An answered question counts as newer too, though it is only a heartbeat.
	sess, _, _ = r.ask("s-5", demoAPI, "question", "Which one?")
	r.age(sess, 10*time.Minute)
	r.event("s-5", demoAPI, "heartbeat", map[string]any{"question_done": true, "text": "Which one?"})
	if body := held("s-5", "turn.end", 60_000, nil); body["ignored"] != true {
		t.Errorf("an outdated turn end was accepted: %v", body)
	}
	r.wantState(sess, "working")

	// Alike, but not the same event: a plain sign of life, and the end of the turn before.
	sess, _, _ = r.ask("s-6", demoAPI, "permission.request", "Bash go test")
	r.age(sess, time.Minute)
	r.event("s-6", demoAPI, "heartbeat", nil)
	held("s-6", "heartbeat", 500, map[string]any{"permission_done": true})
	r.wantState(sess, "working")
	sess = r.event("s-7", demoAPI, "turn.end", nil)["session_id"].(string)
	r.event("s-7", demoAPI, "session.start", nil)
	held("s-7", "turn.end", 1, nil)
	r.wantState(sess, "idle")

	// A session the hub has never seen.
	sess = held("s-4", "question", 60_000, question)["session_id"].(string)
	r.wantState(sess, "needs_you")
}

// age moves a session's events into the past.
func (r *consoleRig) age(sess string, d time.Duration) {
	r.t.Helper()
	at := time.Now().UTC().Add(-d).Format("2006-01-02 15:04:05.000Z")
	for _, ev := range r.list("events", `session="`+sess+`"`) {
		if st, body := r.hub.Super.Do(http.MethodPatch, "/api/collections/events/records/"+ev["id"].(string), map[string]any{"at": at}); st != 200 {
			r.t.Fatalf("age: %d %v", st, body)
		}
	}
}

func (r *consoleRig) wantState(sess, want string) {
	r.t.Helper()
	if got := r.list("sessions", `id="`+sess+`"`)[0]["state"]; got != want {
		r.t.Errorf("session is %v, want %s", got, want)
	}
}

// A session keeps its id when it moves to another project, but what the owner
// wrote was meant for the project the session was in.
func TestMessagesStayWithTheirProject(t *testing.T) {
	r := newConsoleRig(t)
	const other = "github.com/acme/demo-docs"
	ev := r.event("s-1", demoAPI, "session.start", nil)
	sess, proj := ev["session_id"].(string), ev["project_id"].(string)
	if st, body := r.send(sess, "instruct", "Delete the old fixtures", proj, ""); st != 200 {
		t.Fatalf("send: %d %v", st, body)
	}

	r.event("s-1", other, "session.start", nil)
	if got := r.lease("s-1", other); len(got) != 0 {
		t.Errorf("delivered in another project: %v", got[0]["body"])
	}
	if st, body := r.send(sess, "stop", "", r.event("s-1", other, "heartbeat", nil)["project_id"].(string), ""); st != 200 {
		t.Fatalf("stop: %d %v", st, body)
	}

	// A request to stop is for the session, wherever it is.
	r.event("s-1", demoAPI, "session.start", nil)
	got := r.lease("s-1", demoAPI)
	if len(got) != 2 || got[0]["kind"] != "stop" || got[1]["body"] != "Delete the old fixtures" {
		t.Errorf("back in its project it got %v", got)
	}
}

func TestMessageProjectUpgrade(t *testing.T) {
	data, oldMig := t.TempDir(), filepath.Join(t.TempDir(), "migrations")
	if err := os.CopyFS(oldMig, os.DirFS(filepath.Join("..", "pb_migrations"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(oldMig, "a08_message_project.js")); err != nil {
		t.Fatal(err)
	}
	hub := startHubAt(t, data, oldMig, t.TempDir(), nil)
	ws := newWorkspace(t, hub, "Acme")
	_, nodeID := hub.NewNode(t, ws)
	proj := mustCreate(t, hub.Super, "projects", map[string]any{"workspace": ws, "key": demoAPI, "title": "demo-api", "env": "dev"})
	sess := mustCreate(t, hub.Super, "sessions", map[string]any{"node": nodeID, "project": proj, "harness_session_id": "s-1", "state": "working"})
	msg := mustCreate(t, hub.Super, "messages", map[string]any{"session": sess, "kind": "instruct", "body": "Add tests", "seq": 1, "status": "queued", "origin": "web"})
	hub.Close()

	hub = startHubAt(t, data, filepath.Join("..", "pb_migrations"), filepath.Join("..", "pb_hooks"), nil)
	r := &consoleRig{t: t, hub: hub}
	if got := r.list("messages", `id="`+msg+`"`)[0]["project"]; got != proj {
		t.Errorf("a queued message belongs to %v after the upgrade, want %s", got, proj)
	}
}
