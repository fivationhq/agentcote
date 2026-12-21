package itest

import "testing"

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
