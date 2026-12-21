package cmd

import (
	"bytes"
	"encoding/json"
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
}

func newHeldRig(t *testing.T) *heldRig {
	r := &heldRig{t: t, status: 200}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/collections/nodes/auth-with-password" {
			_, _ = w.Write([]byte(`{"token":"` + makeCmdTestJWT("node-acme") + `","record":{"id":"node-acme"}}`))
			return
		}
		var ev coteclient.Event
		_ = json.NewDecoder(req.Body).Decode(&ev)
		r.mu.Lock()
		defer r.mu.Unlock()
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
