package itest

import (
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
)

// consoleRig is one workspace, one owner and one node with helpers for the
// events and messages the console tests keep repeating.
type consoleRig struct {
	t     *testing.T
	hub   *Hub
	owner *Client
	node  *Client
}

func newConsoleRig(t *testing.T) *consoleRig {
	t.Helper()
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 30})
	node, _ := hub.NewNode(t, ws)
	return &consoleRig{t: t, hub: hub, owner: owner, node: node}
}

// event posts one event and returns the hub's response.
func (r *consoleRig) event(sid, key, typ string, payload map[string]any) map[string]any {
	r.t.Helper()
	if payload == nil {
		payload = map[string]any{}
	}
	st, body := r.node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": sid, "project_key": key, "type": typ, "payload": payload,
	})
	if st != http.StatusOK {
		r.t.Fatalf("event %s: %d %v", typ, st, body)
	}
	return body
}

// ask raises a request and returns session id, project id and the new request id.
func (r *consoleRig) ask(sid, key, typ, text string, options ...string) (sess, proj, req string) {
	r.t.Helper()
	ev := r.event(sid, key, typ, map[string]any{"text": text, "options": options})
	sess, proj = ev["session_id"].(string), ev["project_id"].(string)
	for _, it := range r.list("requests", `session="`+sess+`" && summary="`+text+`"`) {
		req = it["id"].(string)
	}
	if req == "" {
		r.t.Fatalf("no request recorded for %q", text)
	}
	return sess, proj, req
}

func (r *consoleRig) list(collection, filter string) []map[string]any {
	r.t.Helper()
	st, body := r.hub.Super.Do(http.MethodGet, "/api/collections/"+collection+"/records?perPage=200&sort=@rowid&filter="+url.QueryEscape(filter), nil)
	if st != http.StatusOK {
		r.t.Fatalf("list %s: %d %v", collection, st, body)
	}
	out := []map[string]any{}
	for _, it := range body["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

func (r *consoleRig) requestStatus(id string) string {
	r.t.Helper()
	items := r.list("requests", `id="`+id+`"`)
	if len(items) != 1 {
		r.t.Fatalf("request %s: %d records", id, len(items))
	}
	return items[0]["status"].(string)
}

func (r *consoleRig) send(sess, kind, body, proj, req string) (int, map[string]any) {
	return r.owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sess, "kind": kind, "body": body,
		"expect": map[string]any{"project_id": proj, "request_id": req},
	})
}

const demoAPI = "github.com/acme/demo-api"

func TestExpectedTarget(t *testing.T) {
	r := newConsoleRig(t)
	refused := func(name, sess, kind, proj, req string, stillOpen ...string) {
		t.Helper()
		before := len(r.list("messages", ""))
		st, body := r.send(sess, kind, "Use the second one", proj, req)
		if st != http.StatusConflict || body["error"] != "session_changed" {
			t.Errorf("%s: want 409 session_changed, got %d %v", name, st, body)
		}
		if after := len(r.list("messages", "")); after != before {
			t.Errorf("%s: a refused message was queued", name)
		}
		for _, id := range stillOpen {
			if got := r.requestStatus(id); got != "open" {
				t.Errorf("%s: request closed by a refused message", name)
			}
		}
	}

	sess, proj, first := r.ask("s-1", demoAPI, "question", "First?", "a", "b")
	_, _, second := r.ask("s-1", demoAPI, "question", "Second?")
	other, _, otherReq := r.ask("s-2", demoAPI, "question", "Other session?")
	perm, _, permReq := r.ask("s-3", demoAPI, "permission.request", "Bash rm")

	refused("older of two", sess, "answer", proj, first, first, second)
	refused("another session's question", sess, "answer", proj, otherReq, second, otherReq)
	refused("unknown question", sess, "answer", proj, "doesnotexist000", second)
	refused("no question named", sess, "answer", proj, "", second)
	refused("permission prompt", perm, "answer", proj, permReq, permReq)
	refused("instruction while a question is open", other, "instruct", proj, "", otherReq)
	refused("wrong project", sess, "answer", "wrongproject000", second, second)

	// A different top-level request_id must not decide what gets linked or closed.
	st, body := r.owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
		"session_id": sess, "kind": "answer", "body": "x", "request_id": first,
		"expect": map[string]any{"project_id": proj, "request_id": second},
	})
	if st != http.StatusBadRequest || body["error"] != "request_id_conflict" {
		t.Errorf("conflicting ids: want 400 request_id_conflict, got %d %v", st, body)
	}

	st, body = r.send(sess, "answer", "Use the second one", proj, second)
	if st != http.StatusOK {
		t.Fatalf("right question: %d %v", st, body)
	}
	if r.requestStatus(second) != "closed" || r.requestStatus(first) != "open" {
		t.Errorf("answering the newest must close only that one: first=%s second=%s", r.requestStatus(first), r.requestStatus(second))
	}
	msg := r.list("messages", `id="`+body["message_id"].(string)+`"`)[0]
	if msg["request"] != second {
		t.Errorf("message linked to %v, want %s", msg["request"], second)
	}
	refused("closed question", sess, "answer", proj, second, first)

	// Without a question: an instruction passes, and stops once the session moves to another project.
	r.event("s-2", demoAPI, "turn.end", nil)
	if st, body := r.send(other, "instruct", "Add tests", proj, ""); st != http.StatusOK {
		t.Errorf("instruct without a question: %d %v", st, body)
	}
	r.event("s-2", "github.com/acme/demo-docs", "turn.end", nil)
	refused("session moved to another project", other, "instruct", proj, "")
	refused("stop after the move", other, "stop", proj, "")
}

func TestExpectedTargetTwoAnswersAtOnce(t *testing.T) {
	r := newConsoleRig(t)
	sess, proj, req := r.ask("s-1", demoAPI, "question", "Which one?")
	codes := make([]int, 10)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = r.send(sess, "answer", "mine", proj, req)
		}()
	}
	wg.Wait()
	count := map[int]int{}
	for _, c := range codes {
		count[c]++
	}
	if count[http.StatusOK] != 1 || count[http.StatusConflict] != 9 {
		t.Fatalf("want one 200 and nine 409, got %v", count)
	}
	if n := len(r.list("messages", "")); n != 1 {
		t.Fatalf("want 1 message, got %d", n)
	}
}

func TestMessageWithoutExpectUnchanged(t *testing.T) {
	r := newConsoleRig(t)
	sess, _, req := r.ask("s-1", demoAPI, "question", "Which one?")
	for i := 0; i < 2; i++ { // the second answers a question that is already closed
		st, body := r.owner.Do(http.MethodPost, "/api/cote/message", map[string]any{
			"session_id": sess, "kind": "answer", "body": "x", "request_id": req,
		})
		if st != http.StatusOK {
			t.Fatalf("answer %d without expect: %d %v", i+1, st, body)
		}
	}
}

func TestSessionsOwnerFields(t *testing.T) {
	r := newConsoleRig(t)
	r.event("s-1", demoAPI, "status", map[string]any{"text": "Tests 14 of 16"})
	r.ask("s-1", demoAPI, "question", "Older?")
	r.ask("s-1", demoAPI, "question", "Newer?")

	get := func(c *Client) (map[string]any, map[string]any) {
		st, body := c.Do(http.MethodGet, "/api/cote/sessions", nil)
		if st != http.StatusOK {
			t.Fatalf("sessions: %d %v", st, body)
		}
		return body, body["sessions"].([]any)[0].(map[string]any)
	}
	body, sess := get(r.owner)
	if body["console"] != float64(1) || sess["last_status"] != "Tests 14 of 16" {
		t.Errorf("owner: console=%v last_status=%v", body["console"], sess["last_status"])
	}
	if q := sess["open_request"].(map[string]any)["summary"]; q != "Newer?" {
		t.Errorf("open_request = %v, want the newest", q)
	}
	body, sess = get(r.node)
	if _, ok := body["console"]; ok {
		t.Error("a node must not see the console field")
	}
	if _, ok := sess["last_status"]; ok {
		t.Error("a node must not see last_status")
	}
}

// lease returns the messages the node's session gets from an ordinary lease.
func (r *consoleRig) lease(sid, key string) []map[string]any {
	r.t.Helper()
	st, body := r.node.Do(http.MethodPost, "/api/cote/lease", map[string]any{"harness_session_id": sid, "project_key": key})
	if st != http.StatusOK {
		r.t.Fatalf("lease: %d %v", st, body)
	}
	out := []map[string]any{}
	for _, m := range body["messages"].([]any) {
		out = append(out, m.(map[string]any))
	}
	return out
}

func TestLeaseCarriesQuestion(t *testing.T) {
	r := newConsoleRig(t)
	long := strings.Repeat("å", 400)
	sess, proj, req := r.ask("s-1", demoAPI, "question", long)
	r.send(sess, "answer", "yes", proj, req)
	r.event("s-1", demoAPI, "turn.end", nil)
	r.send(sess, "instruct", "Add tests", proj, "")

	msgs := r.lease("s-1", demoAPI)
	if len(msgs) != 2 {
		t.Fatalf("want 2 messages, got %v", msgs)
	}
	if want := strings.Repeat("å", 300); msgs[0]["question"] != want {
		t.Errorf("answer question = %v", msgs[0]["question"])
	}
	if msgs[1]["question"] != "" {
		t.Errorf("instruction question = %v, want empty", msgs[1]["question"])
	}
}

func TestQuestionDoneClosesRequest(t *testing.T) {
	r := newConsoleRig(t)
	sess, _, first := r.ask("s-1", demoAPI, "question", "First?")
	_, _, second := r.ask("s-1", demoAPI, "question", "Second?")
	_, _, perm := r.ask("s-1", demoAPI, "permission.request", "Bash ls")
	check := func(step, f, s, p, state string) {
		t.Helper()
		got := []string{r.requestStatus(first), r.requestStatus(second), r.requestStatus(perm), r.list("sessions", `id="`+sess+`"`)[0]["state"].(string)}
		if want := []string{f, s, p, state}; !slices.Equal(got, want) {
			t.Errorf("%s: got %v, want %v", step, got, want)
		}
	}
	done := func(text string) {
		r.event("s-1", demoAPI, "heartbeat", map[string]any{"question_done": true, "text": text})
	}
	r.event("s-1", demoAPI, "heartbeat", nil)
	check("plain heartbeat", "open", "open", "open", "needs_you")
	done("Bash ls")
	check("a permission prompt isn't a question", "open", "open", "open", "needs_you")
	done("First?")
	check("first done", "closed", "open", "open", "needs_you")

	_, _, only := r.ask("s-2", demoAPI, "question", "Only?")
	r.event("s-2", demoAPI, "heartbeat", map[string]any{"question_done": true, "text": "Only?"})
	s2 := r.list("sessions", `harness_session_id="s-2"`)[0]
	if r.requestStatus(only) != "closed" || s2["state"] != "working" {
		t.Errorf("last question done: %s, state %v", r.requestStatus(only), s2["state"])
	}
}

func TestConsoleOpenFlag(t *testing.T) {
	r := newConsoleRig(t)
	open := func() any { return r.event("s-1", demoAPI, "question", map[string]any{"text": "Q?"})["console_open"] }
	list := func(c *Client, path string) {
		t.Helper()
		if st, body := c.Do(http.MethodGet, path, nil); st != http.StatusOK {
			t.Fatalf("%s: %d %v", path, st, body)
		}
	}
	list(r.node, "/api/cote/sessions?console=1")
	list(r.owner, "/api/cote/sessions")
	if got := open(); got != false {
		t.Fatalf("console_open = %v before any console", got)
	}
	list(r.owner, "/api/cote/sessions?console=1")
	if got := open(); got != true {
		t.Fatalf("console_open = %v with a console", got)
	}
	ev := r.event("s-1", demoAPI, "question", map[string]any{"text": "Newest?"})
	if want := r.list("requests", `summary="Newest?"`)[0]["id"]; ev["request_id"] != want {
		t.Errorf("request_id = %v, want %v", ev["request_id"], want)
	}
	if ev := r.event("s-1", demoAPI, "heartbeat", nil); ev["request_id"] != nil || ev["console_open"] != nil {
		t.Errorf("a heartbeat got %v", ev)
	}
}
