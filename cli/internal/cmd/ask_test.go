package cmd

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"agentcote/cli/internal/config"
)

// askHub answers the waiting hook. lease decides each /lease reply from its number, counted from 1.
type askHub struct {
	mu     sync.Mutex
	event  map[string]any
	slow   time.Duration // before the reply to /event
	lease  func(n int) (int, map[string]any)
	events []map[string]any
	leases []map[string]any
	acked  []any
}

func (h *askHub) serve(w http.ResponseWriter, r *http.Request) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	status, out := 200, map[string]any{}
	switch r.URL.Path {
	case "/api/collections/nodes/auth-with-password":
		out = map[string]any{"token": "node-jwt", "record": map[string]any{"id": "node-acme"}}
	case "/api/cote/event":
		h.events = append(h.events, body)
		time.Sleep(h.slow)
		out = h.event
	case "/api/cote/lease":
		h.leases = append(h.leases, body)
		status, out = h.lease(len(h.leases))
	case "/api/cote/ack":
		h.acked = append(h.acked, body["message_ids"].([]any)...)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(out)
}

func waiting(open, console bool, msgs ...map[string]any) map[string]any {
	if msgs == nil {
		msgs = []map[string]any{}
	}
	return map[string]any{"session_id": "s1", "lease_gen": "g1", "messages": msgs, "request_open": open, "console_open": console}
}

func answerMsg(body string) map[string]any {
	return map[string]any{"id": "m1", "kind": "answer", "body": body, "choice": body}
}

func newAskHub(t *testing.T, mode string, lease func(int) (int, map[string]any)) *askHub {
	t.Helper()
	h := &askHub{lease: lease, event: map[string]any{"event_id": "e1", "request_id": "r1", "console_open": true}}
	srv := httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(srv.Close)
	dir := setupEmitEnv(t, srv.URL, "- match: \"*\"\n  workspace: Acme\n", true)
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range cfg.Profiles {
		p.ModeCap = mode
		cfg.Profiles[name] = p
	}
	if err := cfg.Save(); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	poll, most, lost := askPoll, askMax, askLost
	askPoll, askMax, askLost = 10*time.Millisecond, 400*time.Millisecond, 100*time.Millisecond
	t.Cleanup(func() { askPoll, askMax, askLost = poll, most, lost })
	return h
}

const askIn = `{"session_id":"s-1","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":" Say \"yes\"\nor <no>? ","header":"H","options":[{"label":"Yes","description":"d"},{"label":"No"}],"multiSelect":false}]}}`

func ask(t *testing.T, in string) string {
	t.Helper()
	var out bytes.Buffer
	start := time.Now()
	if code := RunAsk([]string{"--harness", "claude-code"}, strings.NewReader(in), &out); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("took %v", d)
	}
	return out.String()
}

func TestAskAnswers(t *testing.T) {
	h := newAskHub(t, "control", func(n int) (int, map[string]any) {
		if n < 3 {
			return 200, waiting(true, true)
		}
		return 200, waiting(false, true, answerMsg("Yes"))
	})
	var got struct {
		Out struct {
			Event    string `json:"hookEventName"`
			Decision string `json:"permissionDecision"`
			Input    struct {
				Questions any               `json:"questions"`
				Answers   map[string]string `json:"answers"`
			} `json:"updatedInput"`
		} `json:"hookSpecificOutput"`
	}
	if raw := ask(t, askIn); json.Unmarshal([]byte(raw), &got) != nil {
		t.Fatalf("output %q", raw)
	}
	var in struct {
		Tool struct {
			Questions any `json:"questions"`
		} `json:"tool_input"`
	}
	_ = json.Unmarshal([]byte(askIn), &in)
	want, _ := json.Marshal(in.Tool.Questions)
	have, _ := json.Marshal(got.Out.Input.Questions)
	if got.Out.Event != "PreToolUse" || got.Out.Decision != "allow" || !bytes.Equal(want, have) {
		t.Errorf("got %+v", got)
	}
	if a := got.Out.Input.Answers; len(a) != 1 || a[" Say \"yes\"\nor <no>? "] != "Yes" {
		t.Errorf("answers %q", a)
	}
	if len(h.acked) != 1 || h.acked[0] != "m1" {
		t.Errorf("confirmed %v", h.acked)
	}
	if h.events[0]["waits"] != true {
		t.Errorf("the hub wasn't told to keep the answer: %v", h.events[0])
	}
	if h.leases[0]["request_id"] != "r1" || h.leases[0]["harness_session_id"] != "s-1" {
		t.Errorf("asked for %v", h.leases[0])
	}
}

func TestAskDoesNotWait(t *testing.T) {
	never := func(int) (int, map[string]any) { return 200, waiting(false, true, answerMsg("Yes")) }
	several := strings.Replace(askIn, `}]}}`, `},{"question":"And then?","options":[]}]}}`, 1)
	for _, tc := range []struct {
		name, mode, in string
		event          map[string]any
	}{
		{"monitor mode", "monitor", askIn, map[string]any{"request_id": "r1", "console_open": true}},
		{"console closed", "control", askIn, map[string]any{"request_id": "r1", "console_open": false}},
		{"older hub", "control", askIn, map[string]any{"event_id": "e1"}},
		{"several questions", "control", several, map[string]any{"request_id": "r1", "console_open": true}},
		{"cut by the hub", "control", strings.Replace(askIn, "or <no>", strings.Repeat("x", 2000), 1), map[string]any{"request_id": "r1", "console_open": true}},
		{"another tool", "control", strings.Replace(askIn, "AskUserQuestion", "Read", 1), map[string]any{"request_id": "r1", "console_open": true}},
		{"not json", "control", "{", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newAskHub(t, tc.mode, never)
			h.event = tc.event
			if out := ask(t, tc.in); out != "" || len(h.leases) != 0 {
				t.Fatalf("output %q, leases %v", out, h.leases)
			}
			if tc.name == "monitor mode" || tc.name == "several questions" || tc.name == "cut by the hub" {
				if h.events[0]["waits"] != nil {
					t.Errorf("it said it would wait: %v", h.events[0])
				}
			}
			if tc.name == "several questions" {
				p := h.events[0]["payload"].(map[string]any)
				if text, _ := p["text"].(string); !strings.HasPrefix(text, "2 questions. Answer them in the session's own terminal.\n1. Say") || !strings.Contains(text, "\n2. And then?") {
					t.Errorf("text %q", text)
				}
				if n, _ := p["options"].(map[string]any); n["questions"] != 2.0 {
					t.Errorf("options %v", p["options"])
				}
			}
		})
	}
	t.Run("hub down", func(t *testing.T) {
		h := newAskHub(t, "control", never)
		cfg, _ := config.Load()
		for name, p := range cfg.Profiles {
			p.HubURL = "http://127.0.0.1:1"
			cfg.Profiles[name] = p
		}
		_ = cfg.Save()
		if out := ask(t, askIn); out != "" || len(h.leases) != 0 {
			t.Fatalf("output %q", out)
		}
	})
	t.Run("switched off", func(t *testing.T) {
		h := newAskHub(t, "control", never)
		t.Setenv("COTE_HOOKS_DISABLED", "1")
		if out := ask(t, askIn); out != "" || len(h.events) != 0 {
			t.Fatalf("output %q", out)
		}
	})
}

func TestAskStopsWaiting(t *testing.T) {
	unsigned := func(t *testing.T) {
		cfg, _ := config.Load()
		for name, p := range cfg.Profiles {
			p.RequireSignedControl, p.OwnerPubKey = true, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
			cfg.Profiles[name] = p
		}
		_ = cfg.Save()
	}
	instruction := map[string]any{"id": "m2", "kind": "instruct", "body": "Go on"}
	for _, tc := range []struct {
		name        string
		lease       func(int) (int, map[string]any)
		setup       func(*testing.T)
		answered    bool
		most, least int // /lease calls
	}{
		{"console closes", func(n int) (int, map[string]any) { return 200, waiting(true, n < 3) }, nil, false, 4, 4},
		{"answered at the terminal", func(n int) (int, map[string]any) { return 200, waiting(n < 3, true) }, nil, false, 4, 4},
		{"last check finds the answer", func(n int) (int, map[string]any) {
			if n == 2 {
				return 200, waiting(false, false, answerMsg("Yes"))
			}
			return 200, waiting(true, false)
		}, nil, true, 2, 2},
		{"too long", func(int) (int, map[string]any) { return 200, waiting(true, true) }, nil, false, 100, 5},
		{"connection lost", func(int) (int, map[string]any) { return 503, nil }, nil, false, 30, 2},
		{"one lost reply", func(n int) (int, map[string]any) {
			if n == 1 {
				return 503, nil
			}
			return 200, waiting(false, true, answerMsg("Yes"))
		}, nil, true, 2, 2},
		{"unsigned answer refused", func(int) (int, map[string]any) { return 200, waiting(false, true, answerMsg("Yes")) }, unsigned, false, 1, 1},
		{"an instruction is not an answer", func(int) (int, map[string]any) { return 200, waiting(false, true, instruction) }, nil, false, 2, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newAskHub(t, "control", tc.lease)
			if tc.setup != nil {
				tc.setup(t)
			}
			if out := ask(t, askIn); (out != "") != tc.answered {
				t.Errorf("output %q", out)
			}
			if n := len(h.leases); n > tc.most || n < tc.least {
				t.Errorf("%d lease calls, want %d to %d", n, tc.least, tc.most)
			}
			if !tc.answered && len(h.acked) != 0 {
				t.Errorf("confirmed %v", h.acked)
			}
		})
	}
}

func TestAskRenewsItsLogin(t *testing.T) {
	h := newAskHub(t, "control", func(n int) (int, map[string]any) {
		if n == 1 {
			return 401, nil
		}
		return 200, waiting(false, true, answerMsg("Yes"))
	})
	if out := ask(t, askIn); out == "" || len(h.leases) != 2 {
		t.Fatalf("output %q after %d calls", out, len(h.leases))
	}
}

func TestAskHookTiming(t *testing.T) {
	raw, err := os.ReadFile("../claudecode/plugin/hooks/hooks.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				Timeout int    `json:"timeout"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	hook := f.Hooks["PreToolUse"][0].Hooks[0]
	// Besides the wait, at worst: sign in, report, two checks that each sign in again, confirm.
	if hook.Command != "cote ask --harness claude-code || cote emit --harness claude-code --from-hook PreToolUse" || time.Duration(hook.Timeout)*time.Second < askMax+askPoll+9*askSend {
		t.Errorf("hook %+v must outlast the wait of %v", hook, askMax)
	}
}

// The hub sends its alerts before it replies, which can take longer than a hook's usual 2 seconds.
func TestAskToleratesSlowAlerts(t *testing.T) {
	h := newAskHub(t, "control", func(int) (int, map[string]any) { return 200, waiting(false, true, answerMsg("Yes")) })
	h.slow = emitHTTPTimeout + 200*time.Millisecond
	if out := ask(t, askIn); out == "" {
		t.Fatal("did not wait for the answer")
	}
}

// Going back to monitor mode takes effect at once, also for a session that is waiting.
func TestAskStopsInMonitorMode(t *testing.T) {
	h := newAskHub(t, "control", nil)
	h.lease = func(n int) (int, map[string]any) {
		if n == 2 {
			cfg, _ := config.Load()
			for name, p := range cfg.Profiles {
				p.ModeCap = config.ModeMonitor
				cfg.Profiles[name] = p
			}
			_ = cfg.Save()
		}
		return 200, waiting(true, true)
	}
	if out := ask(t, askIn); out != "" || len(h.leases) != 2 {
		t.Fatalf("output %q after %d checks", out, len(h.leases))
	}
}

// A cote from before `cote ask` exits with 2, which would block the question.
func TestAskHookWithOlderCLI(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs sh")
	}
	dir := t.TempDir()
	old := "#!/bin/sh\ncase $1 in emit) cat > " + dir + "/got;; *) exit 2;; esac\n"
	if err := os.WriteFile(dir+"/cote", []byte(old), 0o755); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile("../claudecode/plugin/hooks/hooks.json")
	var f struct {
		Hooks map[string][]struct{ Hooks []struct{ Command string } }
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	c := exec.Command("sh", "-c", f.Hooks["PreToolUse"][0].Hooks[0].Command)
	c.Env, c.Stdin = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH")), strings.NewReader("the question")
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if got, _ := os.ReadFile(dir + "/got"); string(got) != "the question" {
		t.Errorf("reported %q", got)
	}
}

// What the owner of the machine changes while a check is on its way counts for the answer it brings.
func TestAskRefusesAnAnswerAfterALocalChange(t *testing.T) {
	profiles := func(change func(*config.Profile)) func() {
		return func() {
			cfg, _ := config.Load()
			for name, p := range cfg.Profiles {
				change(&p)
				cfg.Profiles[name] = p
			}
			_ = cfg.Save()
		}
	}
	rules := func(text string) func() {
		return func() { _ = os.WriteFile(config.ConfigDir()+"/rules.yaml", []byte(text), 0o600) }
	}
	for name, change := range map[string]func(){
		"monitor mode":      profiles(func(p *config.Profile) { p.ModeCap = config.ModeMonitor }),
		"another hub":       profiles(func(p *config.Profile) { p.HubURL = "https://cote.example.com" }),
		"folder ignored":    rules("- match: \"*\"\n  workspace: ignore\n"),
		"another workspace": rules("- match: \"*\"\n  workspace: Globex\n"),
	} {
		t.Run(name, func(t *testing.T) {
			h := newAskHub(t, "control", func(int) (int, map[string]any) {
				change()
				return 200, waiting(false, true, answerMsg("Yes"))
			})
			if out := ask(t, askIn); out != "" || len(h.leases) != 1 || len(h.acked) != 0 {
				t.Fatalf("output %q after %d checks, confirmed %v", out, len(h.leases), h.acked)
			}
		})
	}
}
