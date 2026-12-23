package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
)

// heldRig is a hub that can be told what to answer, and a project that reports to it.
type heldRig struct {
	t      *testing.T
	proj   string
	mu     sync.Mutex
	status int
	got    []string // "<session> <type>" of each accepted event
	during int      // held files while the last request was running
	last   map[string]any
	delay  time.Duration
	login  time.Duration // how long signing in takes
}

func newHeldRig(t *testing.T) *heldRig {
	r := &heldRig{t: t, status: 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/collections/nodes/auth-with-password" {
			time.Sleep(r.login)
			_, _ = w.Write([]byte(`{"token":"` + makeCmdTestJWT("node-acme") + `","record":{"id":"node-acme"}}`))
			return
		}
		var ev coteclient.Event
		raw, _ := io.ReadAll(req.Body)
		_ = json.Unmarshal(raw, &ev)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.last = nil
		_ = json.Unmarshal(raw, &r.last)
		time.Sleep(r.delay)
		r.during = len(r.files())
		if r.status == 200 {
			r.got = append(r.got, ev.HarnessSessionID+" "+ev.Type)
		}
		w.WriteHeader(r.status)
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)
	r.proj = setupEmitEnv(t, srv.URL, "- match: \"*\"\n  workspace: Acme\n", true)
	t.Chdir(r.proj)
	return r
}

func (r *heldRig) files() []string {
	f, _ := filepath.Glob(filepath.Join(config.StateDir(), "held", "*.json"))
	return f
}

func (r *heldRig) hub(status int) { r.mu.Lock(); r.status = status; r.mu.Unlock() }

func (r *heldRig) hook(sid, hook string) {
	r.t.Helper()
	var out bytes.Buffer
	in := `{"session_id":"` + sid + `","tool_name":"Bash","cwd":"` + r.proj + `"}`
	if code := RunEmit([]string{"--harness", "claude-code", "--from-hook", hook}, strings.NewReader(in), &out); code != 0 || out.Len() != 0 {
		r.t.Fatalf("%s: exit %d, output %q", hook, code, out.String())
	}
}

func (r *heldRig) emit(sid, typ, payload string) {
	r.t.Helper()
	var out bytes.Buffer
	if code := RunEmit([]string{"--type", typ, "--session-id", sid, "--payload-json", payload}, strings.NewReader(""), &out); code != 0 {
		r.t.Fatalf("%s: exit %d", typ, code)
	}
}

// later makes the held events old enough that no hook can still be sending them.
func (r *heldRig) later(d time.Duration) {
	at := time.Now().Add(-d)
	for _, f := range r.files() {
		_ = os.Chtimes(f, at, at)
	}
}

func (r *heldRig) want(held int, got ...string) {
	r.t.Helper()
	if n := len(r.files()); n != held {
		r.t.Errorf("%d events held, want %d", n, held)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !reflect.DeepEqual(r.got, got) {
		r.t.Errorf("hub got %q, want %q", r.got, got)
	}
}

func TestEventsSurviveAnOutage(t *testing.T) {
	r := newHeldRig(t)
	r.hook("A", "PermissionRequest")
	r.want(0, "A permission.request")
	r.hub(503)
	r.hook("A", "Stop")
	r.hook("A", "SessionEnd")
	r.want(1, "A permission.request")
	if info, _ := os.Stat(r.files()[0]); info.Mode().Perm() != 0600 {
		t.Errorf("held event has mode %v", info.Mode().Perm())
	}
	r.later(time.Minute)
	r.hub(200)
	r.hook("B", "Stop")
	r.want(0, "A permission.request", "B turn.end", "A session.end")
}

// Claude Code kills a slow SessionEnd hook, so the event must be on disk before it is sent.
func TestEventIsHeldWhileItIsSent(t *testing.T) {
	r := newHeldRig(t)
	r.hook("A", "SessionEnd")
	if r.during != 1 {
		t.Errorf("%d events on disk during the request, want 1", r.during)
	}
	r.want(0, "A session.end")
}

func TestNewerNewsReplacesAHeldEvent(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "PermissionRequest")
	r.hook("B", "Stop")
	r.later(time.Minute)
	r.hub(200)
	r.hook("A", "UserPromptSubmit")
	r.want(0, "A session.start", "B turn.end")

	r.hub(503)
	r.hook("A", "Stop")
	r.hub(200)
	var out, errOut bytes.Buffer
	if code := RunStatus([]string{"--session-id", "A", "Working on it"}, &out, &errOut); code != 0 {
		t.Fatal(errOut.String())
	}
	r.want(0, "A session.start", "B turn.end", "A status")
}

func TestEventsThatAreNotHeld(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "Notification") // says nothing about the state
	r.hub(400)
	r.hook("A", "Stop") // the hub will never accept it
	r.want(0)

	// Another hook may still be sending a fresh one.
	r.hub(503)
	r.hook("A", "Stop")
	r.hub(200)
	r.hook("B", "Stop")
	r.want(1, "B turn.end")

	// Reporting was switched off for its folder.
	r.later(time.Minute)
	other := t.TempDir()
	_ = os.WriteFile(filepath.Join(r.proj, ".cote-disable"), nil, 0600)
	t.Chdir(other)
	r.hook("B", "UserPromptSubmit")
	r.want(0, "B turn.end", "B session.start")
}

func TestHeldEventsExpire(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "Stop")
	r.later(8 * 24 * time.Hour)
	r.hub(200)
	r.hook("B", "Stop")
	r.want(0, "B turn.end")
}

func TestHeldEventsStayWithTheirHub(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "PermissionRequest")
	r.later(time.Minute)

	// Another hub answers, for example in a shell with other settings.
	other := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		other++
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	t.Setenv("COTE_HUB_URL", srv.URL)
	t.Setenv("COTE_NODE_TOKEN", "cote_nt_demo")
	r.hook("B", "Stop")
	if other != 1 {
		t.Errorf("the other hub got %d requests, want only its own", other)
	}
	r.want(1)

	t.Setenv("COTE_HUB_URL", "")
	r.hub(200)
	r.hook("C", "Stop")
	r.want(0, "C turn.end", "A permission.request")
}

// A session that goes on in another workspace is another session for the hub.
func TestHeldEventsStayWithTheirWorkspace(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "SessionEnd")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer srv.Close()
	t.Setenv("COTE_HUB_URL", srv.URL)
	t.Setenv("COTE_NODE_TOKEN", "cote_nt_demo")
	r.hook("A", "UserPromptSubmit")
	r.want(1)
	var out, errOut bytes.Buffer
	if code := RunStatus([]string{"--session-id", "A", "On it."}, &out, &errOut); code != 0 {
		t.Fatalf("status: %d %s", code, errOut.String())
	}
	r.want(1)

	t.Setenv("COTE_HUB_URL", "")
	r.later(time.Minute)
	r.hub(200)
	r.hook("B", "Stop")
	r.want(0, "B turn.end", "A session.end")
}

// A shell without the token, and a folder no rule covers: not this hook's to send, but not lost either.
func TestHeldEventsWaitForTheirSettings(t *testing.T) {
	r := newHeldRig(t)
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer down.Close()
	t.Setenv("COTE_HUB_URL", down.URL)
	t.Setenv("COTE_NODE_TOKEN", "cote_nt_demo")
	r.hook("A", "SessionEnd")
	r.later(time.Minute)
	t.Setenv("COTE_HUB_URL", "")
	rules := filepath.Join(config.ConfigDir(), "rules.yaml")
	was, _ := os.ReadFile(rules)
	_ = os.WriteFile(rules, []byte("- match: \"*\"\n  workspace: Globex\n"), 0600)
	sendHeld(time.Now())
	r.want(1)
	_ = os.WriteFile(rules, []byte("- match: \"github.com/acme/other\"\n  workspace: Acme\n"), 0600)
	sendHeld(time.Now())
	r.want(1)
	// Ignoring the folder is a decision, though: nothing of it may be sent later.
	_ = os.WriteFile(rules, []byte("- match: \"*\"\n  workspace: ignore\n"), 0600)
	sendHeld(time.Now())
	r.want(0)
	_ = os.WriteFile(rules, was, 0600)
}

// The hub needs the age to tell a late event from a new one.
func TestHeldEventsSayHowOldTheyAre(t *testing.T) {
	r := newHeldRig(t)
	r.hook("A", "Stop")
	if r.last["held_ms"] != nil {
		t.Errorf("a new event has held_ms %v", r.last["held_ms"])
	}
	r.hub(503)
	r.hook("A", "SessionEnd")
	r.later(time.Minute)
	r.hub(200)
	r.hook("B", "Stop")
	if ms, _ := r.last["held_ms"].(float64); ms < 59_000 || ms > 90_000 {
		t.Errorf("held_ms = %v after a minute", r.last["held_ms"])
	}
}

func TestHeldAnswersAddUp(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	done := func(p map[string]any) coteclient.Event {
		return coteclient.Event{HarnessSessionID: "A", Type: "heartbeat", Payload: p}
	}
	holdEvent(heldEvent{Event: done(map[string]any{"question_done": true, "text": "Which one?"})})
	holdEvent(heldEvent{Event: done(map[string]any{"permission_done": true})})
	files := heldFiles("A", "")
	if len(files) != 1 {
		t.Fatalf("%d files", len(files))
	}
	raw, _ := os.ReadFile(files[0])
	var h heldEvent
	_ = json.Unmarshal(raw, &h)
	if h.Event.Payload["question_done"] != true || h.Event.Payload["permission_done"] != true || h.Event.Payload["text"] != "Which one?" {
		t.Errorf("held %v", h.Event.Payload)
	}
}

func TestFinishingAnEventKeepsANewerOne(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	first, _ := holdEvent(heldEvent{Event: coteclient.Event{HarnessSessionID: "A", Type: "turn.end"}})
	second, _ := holdEvent(heldEvent{Event: coteclient.Event{HarnessSessionID: "A", Type: "session.end"}})
	_ = os.Remove(first)
	if got := heldFiles("A", ""); len(got) != 1 || got[0] != second {
		t.Errorf("left %v, want %s", got, second)
	}
}

func TestResendingKeepsHooksShort(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	for _, sid := range []string{"A", "B", "C", "D"} {
		r.hook(sid, "Stop")
	}
	r.later(time.Minute)
	r.hub(200)
	r.delay = 800 * time.Millisecond
	start := time.Now()
	r.hook("E", "Stop")
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the hook took %v", took)
	}
}

// Signing in and sending share the hook's time.
func TestASlowLoginKeepsHooksShort(t *testing.T) {
	r := newHeldRig(t)
	r.login, r.delay = 1600*time.Millisecond, 1900*time.Millisecond
	start := time.Now()
	r.hook("A", "Stop")
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the hook took %v", took)
	}
	if n := len(r.files()); n != 1 {
		t.Errorf("%d events held, want the one that didn't get through", n)
	}
}

// The hub is back between the two: the first answer must not get lost.
func TestHeldAnswerGoesAlongWithTheNextOne(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "PermissionRequest")
	r.emit("A", "heartbeat", `{"question_done":true,"text":"Which one?"}`)
	r.hub(200)
	r.emit("A", "heartbeat", `{"permission_done":true}`)
	p, _ := r.last["payload"].(map[string]any)
	if p["question_done"] != true || p["permission_done"] != true {
		t.Errorf("the hub got %v", p)
	}
	r.want(0, "A heartbeat")
}

// The turn ends while a background agent waits for a permission the hub never heard of.
func TestTurnEndKeepsAHeldPermission(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "PermissionRequest")
	r.emit("A", "turn.end", `{"agents_waiting":true}`)
	r.want(1)
	r.later(time.Minute)
	r.hub(200)
	r.hook("B", "Stop")
	r.want(0, "B turn.end", "A permission.request")
}

// Behind a proxy that adds the credentials, the CLI can't tell which node it is.
func TestNothingIsHeldForAnUnknownNode(t *testing.T) {
	r := newHeldRig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	t.Setenv("COTE_HUB_URL", srv.URL)
	t.Setenv("COTE_AUTH_MODE", "proxy")
	r.hook("A", "Stop")
	r.want(0)
}

func TestASlowHubGetsHeldEventsToo(t *testing.T) {
	r := newHeldRig(t)
	r.hub(503)
	r.hook("A", "SessionEnd")
	r.later(time.Minute)
	r.hub(200)
	r.delay = 950 * time.Millisecond
	start := time.Now()
	r.hook("B", "Stop")
	r.want(0, "B turn.end", "A session.end")
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("the hook took %v", took)
	}
}
