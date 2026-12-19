package cmd

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/secrets"
	"agentcote/cli/internal/signing"
)

const consolePass = "demo-passphrase-123"

// fakeConsoleHub answers the routes the console uses and records what it was sent.
type fakeConsoleHub struct {
	*httptest.Server
	mu       sync.Mutex
	sessions []coteclient.SessionSummary
	console  int
	status   int           // reply to /message
	listing  int           // reply to /sessions
	delay    time.Duration // before the reply to /message
	waiting  bool          // the session waits for the answer
	old      bool          // has no console routes
	onSend   func()        // runs, locked, when a message arrives
	sent     []map[string]any
	tokens   map[string]bool
	seen     int
	priv     ed25519.PrivateKey
	backup   string
}

func newFakeConsoleHub(t *testing.T, signed bool) *fakeConsoleHub {
	t.Helper()
	h := &fakeConsoleHub{console: 1, status: 200, listing: 200, tokens: map[string]bool{},
		sessions: []coteclient.SessionSummary{sess("a", openReq("r1", "question", "Which split?", "Held-out", "Validation"))}}
	if signed {
		_, h.priv, _ = ed25519.GenerateKey(nil)
		var err error
		if h.backup, err = signing.EncryptBackup(h.priv.Seed(), consolePass); err != nil {
			t.Fatal(err)
		}
	}
	h.Server = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.Close)
	return h
}

func (h *fakeConsoleHub) set(f func()) { h.mu.Lock(); defer h.mu.Unlock(); f() }

func (h *fakeConsoleHub) messages() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]map[string]any(nil), h.sent...)
}

func (h *fakeConsoleHub) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.seen++
	h.tokens[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")] = true
	reply := func(status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	if h.old && r.URL.Path == "/api/cote/auth/console/redeem" {
		reply(404, map[string]any{"status": 404, "message": "The requested resource wasn't found.", "data": map[string]any{}})
		return
	}
	switch r.URL.Path {
	case "/api/cote/auth/qr/redeem", "/api/cote/auth/console/redeem":
		reply(200, map[string]any{"token": "new-owner-login", "record": map[string]any{"email": "owner@example.com"}})
	case "/api/cote/signing-key":
		out := map[string]any{"enabled": h.priv != nil}
		if h.priv != nil {
			pub := h.priv.Public().(ed25519.PublicKey)
			out["public_key"], out["key_id"], out["encrypted_backup"] = base64.RawURLEncoding.EncodeToString(pub), signing.KeyID(pub), h.backup
		}
		reply(200, out)
	case "/api/cote/sessions":
		if r.URL.Query().Get("console") != "1" {
			reply(400, map[string]any{"error": "console flag missing"})
			return
		}
		out := map[string]any{"sessions": h.sessions}
		if h.console != 0 {
			out["console"] = h.console
		}
		reply(h.listing, out)
	case "/api/cote/message":
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		h.sent = append(h.sent, m)
		if h.onSend != nil {
			h.onSend()
		}
		if h.delay > 0 {
			h.mu.Unlock()
			time.Sleep(h.delay)
			h.mu.Lock()
		}
		errText := map[int]string{409: "session_changed", 400: "session_ended"}[h.status]
		reply(h.status, map[string]any{"error": errText, "message_id": "m1", "waiting": h.waiting})
	default:
		reply(404, map[string]any{})
	}
}

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}
func (l *lockedBuffer) String() string { l.mu.Lock(); defer l.mu.Unlock(); return l.b.String() }

// consoleRun is a console with a scripted owner at the keyboard.
type consoleRun struct {
	t      *testing.T
	keys   *io.PipeWriter
	out    *lockedBuffer
	read   int
	opened int
	done   chan int
}

func runTestConsole(t *testing.T, h *fakeConsoleHub, pair bool) *consoleRun {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_SECRETS_BACKEND", "file")
	if err := secrets.Store("owner:default", "old-token"); err != nil {
		t.Fatal(err)
	}
	look := consoleLookTime
	consoleLookTime = 30 * time.Millisecond
	t.Cleanup(func() { consoleLookTime = look })
	pr, pw := io.Pipe()
	r := &consoleRun{t: t, keys: pw, out: &lockedBuffer{}, done: make(chan int, 1)}
	t.Cleanup(func() { pw.Close() })
	tio := consoleIO{in: pr, out: r.out, raw: func() (func(), error) { return func() {}, nil }, width: func() int { return 120 },
		browse: func(link string) error {
			r.opened++
			_, frag, _ := strings.Cut(link, "#/console?")
			q, _ := url.ParseQuery(frag)
			go func() {
				if resp, err := http.Get("http://127.0.0.1:" + q.Get("port") + "/callback?code=c&state=" + q.Get("state")); err == nil {
					resp.Body.Close()
				}
			}()
			return nil
		}}
	client := coteclient.New(h.URL, 400*time.Millisecond)
	go func() { r.done <- startConsole(context.Background(), client, pair, 20*time.Millisecond, tio) }()
	return r
}

// expect waits until the console prints text after what earlier calls saw.
func (r *consoleRun) expect(text string) {
	r.t.Helper()
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if i := strings.Index(r.out.String()[r.read:], text); i >= 0 {
			r.read += i + len(text)
			return
		}
	}
	r.t.Fatalf("console never printed %q; after the last match: %q", text, r.out.String()[r.read:])
}

func (r *consoleRun) enter(line string) {
	time.Sleep(50 * time.Millisecond) // an owner reads before typing
	_, _ = io.WriteString(r.keys, line+"\r")
}

func (r *consoleRun) exit(want int) {
	r.t.Helper()
	select {
	case code := <-r.done:
		if code != want {
			r.t.Fatalf("exit %d, want %d: %q", code, want, r.out.String())
		}
	case <-time.After(5 * time.Second):
		r.t.Fatalf("still running: %q", r.out.String())
	}
}

func TestConsoleAnswer(t *testing.T) {
	h := newFakeConsoleHub(t, true)
	r := runTestConsole(t, h, false)
	r.expect("Signed in as owner@example.com.")
	r.expect("Signing passphrase")
	r.enter("wrong")
	r.expect("That passphrase is wrong.")
	r.enter(consolePass)
	r.expect("1 session, 1 needs you. Type ? for help.")
	r.enter("1")
	r.expect("2) Validation")
	r.enter("1 2")
	r.expect("Queued for demo-a: Validation")
	r.enter("quit")
	r.exit(0)

	m := h.messages()
	if len(m) != 1 {
		t.Fatalf("sent %v", m)
	}
	expect, _ := m[0]["expect"].(map[string]any)
	if m[0]["kind"] != "answer" || m[0]["body"] != "Validation" || m[0]["choice"] != "Validation" || m[0]["request_id"] != "r1" ||
		expect["project_id"] != "p-a" || expect["request_id"] != "r1" {
		t.Errorf("message %v", m[0])
	}
	raw, _ := json.Marshal(m[0])
	var env signing.Envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatal(err)
	}
	pub := h.priv.Public().(ed25519.PublicKey)
	if err := signing.VerifyControl(base64.RawURLEncoding.EncodeToString(pub), signing.KeyID(pub), env, time.Now()); err != nil {
		t.Errorf("signature: %v", err)
	}
	if strings.Contains(r.out.String(), consolePass) {
		t.Error("the passphrase was shown")
	}
}

func TestConsoleChanged(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	r := runTestConsole(t, h, false)
	r.expect("needs you")
	r.enter("1")
	r.expect("2) Validation")
	h.set(func() {
		h.status = 409
		h.sessions = []coteclient.SessionSummary{sess("a", openReq("r1", "question", "Which split?", "Held-out", "Validation"))}
	})
	r.enter("1 2")
	r.expect("Nothing was sent. This session has changed:")
	r.expect("Which split?")
	r.enter("quit")
	r.exit(0)
}

func TestConsoleTimeoutNoRetry(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.delay = 700 * time.Millisecond
	r := runTestConsole(t, h, false)
	r.expect("needs you")
	r.enter("1")
	r.expect("2) Validation")
	r.enter("1 1")
	r.expect("No reply from the hub. The message may have been queued; check before sending it again.")
	time.Sleep(600 * time.Millisecond)
	r.enter("quit")
	r.exit(0)
	if n := len(h.messages()); n != 1 {
		t.Fatalf("%d requests, want 1", n)
	}
}

func TestConsoleSaysWhenItIsRead(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	codex := sess("a", nil)
	codex.Harness = "codex"
	h.sessions = []coteclient.SessionSummary{codex}
	r := runTestConsole(t, h, false)
	r.expect("codex")
	r.enter("1 Add tests")
	r.expect("Queued for demo-a: Add tests\r\nCodex reads it when its agent runs \"cote inbox\".")
	r.enter("quit")
	r.exit(0)
}

func TestConsoleRefusedByHub(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.status = 400
	r := runTestConsole(t, h, false)
	r.expect("needs you")
	r.enter("1")
	r.expect("2) Validation")
	r.enter("1 1")
	r.expect("Nothing was sent: ")
	r.expect("session_ended")
	r.enter("quit")
	r.exit(0)
}

func TestConsoleExpired(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	r := runTestConsole(t, h, false)
	r.expect("needs you")
	h.set(func() { h.listing = 401 })
	r.expect("Your login has expired. Start cote console again.")
	r.exit(1)
}

func TestConsoleConnectionLostAndBack(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	r := runTestConsole(t, h, false)
	r.expect("needs you")
	h.set(func() { h.listing = 500 })
	r.expect("The hub can't be reached")
	time.Sleep(200 * time.Millisecond)
	h.set(func() { h.listing = 200 })
	r.expect("Connected again.")
	r.enter("quit")
	r.exit(0)
	if n := strings.Count(r.out.String(), "can't be reached"); n != 1 {
		t.Errorf("said it %d times", n)
	}
}

func TestConsoleAlertsOnANewQuestion(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.sessions = []coteclient.SessionSummary{sess("a", nil)}
	r := runTestConsole(t, h, false)
	r.expect("1 session, none needs you.")
	h.set(func() { h.sessions = []coteclient.SessionSummary{sess("a", openReq("r9", "question", "Delete\nit?"))} })
	r.expect("1 demo-a needs you: Delete it?")
	r.enter("1 yes") // never opened, so it must not be sent
	r.expect("Nothing was sent. Session 1 is asking this now:")
	r.enter("quit")
	r.exit(0)
	if n := len(h.messages()); n != 0 {
		t.Fatalf("sent %v", h.messages())
	}
}

// A line typed before the console showed something new must not act on it.
func TestConsoleIgnoresLinesTypedAhead(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	r := runTestConsole(t, h, false)
	r.expect("needs you")
	_, _ = io.WriteString(r.keys, "1 2\r1 2\r")
	r.expect("is asking this now:")
	r.expect("Something new appeared while you were typing")
	r.enter("")
	r.expect("NEEDS YOU")
	r.enter("quit")
	r.exit(0)
	if n := len(h.messages()); n != 0 {
		t.Fatalf("sent %v", h.messages())
	}
}

func TestConsolePastedLinesStayOneMessage(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.sessions = []coteclient.SessionSummary{sess("a", nil), sess("b", nil)}
	r := runTestConsole(t, h, false)
	r.expect("Type ? for help.")
	r.expect("demo-b")
	time.Sleep(50 * time.Millisecond)
	_, _ = io.WriteString(r.keys, "1 \x1b[200~Steps:\r2 remove the cache\x1b[201~\r")
	r.expect("Queued for demo-a: Steps: 2 remove the cache")
	r.enter("quit")
	r.exit(0)
	if n := len(h.messages()); n != 1 {
		t.Fatalf("sent %v", h.messages())
	}
}

func TestConsolePair(t *testing.T) {
	for _, ssh := range []string{"", "192.0.2.1 5000 192.0.2.2 22"} {
		h := newFakeConsoleHub(t, false)
		t.Setenv("SSH_CONNECTION", ssh)
		r := runTestConsole(t, h, ssh == "")
		r.expect("Pairing code")
		_, _ = io.WriteString(r.keys, "ABCD-EFGH\n")
		r.expect("Signed in as owner@example.com.")
		r.expect("needs you")
		r.enter("quit")
		r.exit(0)
		if r.opened != 0 {
			t.Error("opened a browser")
		}
	}
}

func TestConsoleSkippedPassphrase(t *testing.T) {
	h := newFakeConsoleHub(t, true)
	r := runTestConsole(t, h, false)
	r.expect("Signing passphrase")
	r.enter("")
	r.expect("Messages will not be signed. Machines that require signatures will refuse them.")
	r.enter("quit")
	r.exit(0)
}

func TestConsoleOldHub(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.console = 0
	r := runTestConsole(t, h, false)
	r.expect("This hub is older than cote console needs. Upgrade the hub first.")
	r.exit(1)
}

func TestConsoleNeedsTerminal(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	var out, errBuf bytes.Buffer
	if code := RunConsole(nil, strings.NewReader("1 go\n"), &out, &errBuf); code != 2 || errBuf.String() != "error: cote console needs a terminal.\n" {
		t.Fatalf("exit %d: %q", code, errBuf.String())
	}
	if h.seen != 0 {
		t.Fatal("made a request")
	}
}

func TestConsoleSavesNothing(t *testing.T) {
	h := newFakeConsoleHub(t, true)
	r := runTestConsole(t, h, false)
	r.expect("Signing passphrase")
	r.enter(consolePass)
	r.expect("needs you")
	r.enter("1")
	r.expect("2) Validation")
	r.enter("1 1")
	r.expect("Queued for demo-a")
	r.enter("quit")
	r.exit(0)
	if h.tokens["old-token"] || !h.tokens["new-owner-login"] {
		t.Errorf("logins used: %v", h.tokens)
	}
	seed := base64.RawURLEncoding.EncodeToString(h.priv.Seed())
	for _, dir := range []string{os.Getenv("XDG_CONFIG_HOME"), os.Getenv("XDG_STATE_HOME")} {
		_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, _ := os.ReadFile(p)
			for _, secret := range []string{"new-owner-login", consolePass, seed} {
				if bytes.Contains(data, []byte(secret)) {
					t.Errorf("%s holds a secret", p)
				}
			}
			return nil
		})
	}
}

// An old hub's dashboard has no approval page, so waiting for it would hang.
func TestConsoleOldHubBeforeSignIn(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.old = true
	r := runTestConsole(t, h, false)
	r.expect("upgrade the hub")
	r.exit(1)
	if r.opened != 0 {
		t.Error("opened a browser")
	}
}

// A session whose own dialog is already open doesn't see the answer until its turn ends.
func TestConsoleSaysWhenNothingWaits(t *testing.T) {
	const late = "may already be open in its own terminal"
	for _, waiting := range []bool{false, true} {
		h := newFakeConsoleHub(t, false)
		h.waiting = waiting
		r := runTestConsole(t, h, false)
		r.expect("needs you")
		r.enter("1")
		r.expect("2) Validation")
		r.enter("1 2")
		r.expect("Queued for demo-a: Validation")
		r.enter("quit")
		r.exit(0)
		if strings.Contains(r.out.String(), late) == waiting {
			t.Errorf("waiting %v: %q", waiting, r.out.String())
		}
	}
}

// Lines pasted into a terminal that doesn't mark pasted text.
func TestConsoleUnmarkedPasteSendsOneMessage(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.sessions = []coteclient.SessionSummary{sess("a", nil), sess("b", nil)}
	r := runTestConsole(t, h, false)
	r.expect("demo-b")
	r.enter("1 review this\r2 delete it\r2 and this")
	r.expect("Queued for demo-a: review this")
	r.expect("Nothing was sent")
	r.expect("Nothing was sent")
	r.enter("quit")
	r.exit(0)
	if n := len(h.messages()); n != 1 {
		t.Fatalf("sent %v", h.messages())
	}
}

// The owner starts a reply, another question takes its place on the screen, then Enter.
func TestConsoleRefusesALineBegunBeforeTheChange(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.status, h.delay = 409, 150*time.Millisecond
	h.onSend = func() {
		h.sessions = []coteclient.SessionSummary{sess("a", openReq("r2", "question", "Delete it?", "Yes", "No"))}
	}
	r := runTestConsole(t, h, false)
	r.expect("needs you")
	r.enter("1")
	r.expect("2) Validation")
	r.enter("1 1")
	time.Sleep(40 * time.Millisecond)
	_, _ = io.WriteString(r.keys, "1 ")
	r.expect("2) No")
	time.Sleep(60 * time.Millisecond)
	_, _ = io.WriteString(r.keys, "1\r")
	r.expect("Something new appeared while you were typing")
	r.enter("quit")
	r.exit(0)
	if n := len(h.messages()); n != 1 {
		t.Fatalf("sent %v", h.messages())
	}
}

// The terminal reads 256 bytes at a time, and a message takes a while to send:
// the lines after that are still part of the paste.
func TestConsoleLongUnmarkedPasteSendsOneMessage(t *testing.T) {
	h := newFakeConsoleHub(t, false)
	h.sessions = []coteclient.SessionSummary{sess("a", nil), sess("b", nil)}
	h.delay = 100 * time.Millisecond
	r := runTestConsole(t, h, false)
	r.expect("demo-b")
	rest := strings.Repeat("\r2 "+strings.Repeat("x", 150), 5)
	r.enter("1 review this" + rest)
	r.expect("Queued for demo-a: review this")
	time.Sleep(700 * time.Millisecond) // more than five sends would take
	r.enter("quit")
	r.exit(0)
	refused := strings.Count(r.out.String(), "Nothing was sent. This line came in together")
	if n := len(h.messages()); n != 1 || refused != 5 {
		t.Fatalf("sent %d messages, refused %d lines", n, refused)
	}
}
