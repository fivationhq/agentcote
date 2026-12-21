package itest

import (
	"os"
	"path/filepath"
	"testing"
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
