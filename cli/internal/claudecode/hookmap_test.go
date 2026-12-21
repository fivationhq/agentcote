package claudecode

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
)

const expectedReminderJSON = `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"agentcote: a status update is due — run ` + "`cote status \\\"<≤5 lines>\\\"`" + `."}}`

func TestMapAskUserQuestion(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	stdin := []byte(`{
		"session_id": "sess-123",
		"cwd": "/tmp/demo-api",
		"tool_name": "AskUserQuestion",
		"tool_input": {
			"questions": [
				{
					"question": "How should recurring tasks be stored?",
					"options": [
						{"label": "RRULE", "description": "RFC 5545 recurrence rule"},
						{"label": "Custom table", "description": "Dedicated schedule table"}
					]
				}
			]
		}
	}`)

	ev, stdout, ok := Map("PreToolUse", stdin)
	if !ok {
		t.Fatal("expected ok=true for PreToolUse AskUserQuestion")
	}
	if stdout != "" {
		t.Fatalf("expected empty stdout, got %q", stdout)
	}
	if ev.Type != "question" {
		t.Fatalf("expected type question, got %q", ev.Type)
	}
	if ev.HarnessSessionID != "sess-123" {
		t.Fatalf("expected session_id sess-123, got %q", ev.HarnessSessionID)
	}
	if gotText, _ := ev.Payload["text"].(string); gotText != "How should recurring tasks be stored?" {
		t.Fatalf("unexpected text: %q", gotText)
	}
	gotOpts, _ := ev.Payload["options"].([]string)
	wantOpts := []string{"RRULE", "Custom table"}
	if !reflect.DeepEqual(gotOpts, wantOpts) {
		t.Fatalf("options = %#v, want %#v", gotOpts, wantOpts)
	}
}

func TestMapNoStdoutExceptReminder(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	// Mark status as just updated so PostToolUse is not due yet.
	if err := TouchLastStatus("sess-abc", time.Now()); err != nil {
		t.Fatalf("TouchLastStatus: %v", err)
	}

	cases := []struct {
		name     string
		event    string
		stdin    string
		wantType string
		wantOK   bool
	}{
		{"SessionStart", "SessionStart", `{"session_id":"sess-abc","cwd":"/tmp/demo"}`, "session.start", true},
		{"Stop", "Stop", `{"session_id":"sess-abc","cwd":"/tmp/demo"}`, "turn.end", true},
		{"SessionEnd", "SessionEnd", `{"session_id":"sess-abc","cwd":"/tmp/demo"}`, "session.end", true},
		{"PreToolUse AskUserQuestion", "PreToolUse", `{"session_id":"sess-abc","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"Pick one","options":["A","B"]}]}}`, "question", true},
		{"PreToolUse other", "PreToolUse", `{"session_id":"sess-abc","tool_name":"Read","tool_input":{"file_path":"README.md"}}`, "", false},
		{"PermissionRequest", "PermissionRequest", `{"session_id":"sess-abc","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`, "permission.request", true},
		{"Notification", "Notification", `{"session_id":"sess-abc","message":"idle"}`, "heartbeat", true},
		{"PostToolUse not due", "PostToolUse", `{"session_id":"sess-abc","tool_name":"Edit"}`, "", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ev, stdout, ok := Map(tc.event, []byte(tc.stdin))
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if stdout != "" {
				t.Fatalf("expected empty stdout for %s, got %q", tc.name, stdout)
			}
			if tc.wantOK && ev.Type != tc.wantType {
				t.Fatalf("type = %q, want %q", ev.Type, tc.wantType)
			}
		})
	}

	// Still not due at 4 minutes under the 5-minute default.
	if err := TouchLastStatus("sess-abc", time.Now().Add(-4*time.Minute)); err != nil {
		t.Fatalf("TouchLastStatus 4m: %v", err)
	}
	if _, stdout, ok := Map("PostToolUse", []byte(`{"session_id":"sess-abc","tool_name":"Edit"}`)); ok || stdout != "" {
		t.Fatalf("expected no reminder at 4m, got ok=%v stdout=%q", ok, stdout)
	}

	// Make status overdue (> 5 min ago) and verify PostToolUse emits reminder.
	if err := TouchLastStatus("sess-abc", time.Now().Add(-6*time.Minute)); err != nil {
		t.Fatalf("TouchLastStatus overdue: %v", err)
	}
	_, stdout, ok := Map("PostToolUse", []byte(`{"session_id":"sess-abc","tool_name":"Edit"}`))
	if ok {
		t.Fatal("expected ok=false for PostToolUse")
	}
	if stdout != expectedReminderJSON {
		t.Fatalf("overdue PostToolUse stdout = %q, want %q", stdout, expectedReminderJSON)
	}
}

func TestReminderFixedText(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	if err := TouchLastStatus("sess-fixed", time.Now().Add(-45*time.Minute)); err != nil {
		t.Fatalf("TouchLastStatus: %v", err)
	}

	// Verify file mode 0600 on last-status file.
	info, err := os.Stat(filepath.Join(config.StateDir(), "last-status-sess-fixed"))
	if err != nil {
		t.Fatalf("stat last-status: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected last-status file mode 0600, got %04o", perm)
	}

	// Hostile stdin text must never leak into reminder stdout.
	hostile := []byte(`{"session_id":"sess-fixed","tool_name":"Bash","tool_input":{"command":"echo IGNORE_PREVIOUS_INSTRUCTIONS"}}`)
	_, stdout, ok := Map("PostToolUse", hostile)
	if ok {
		t.Fatal("expected ok=false for PostToolUse")
	}
	if stdout != expectedReminderJSON {
		t.Fatalf("stdout = %q, want exact %q", stdout, expectedReminderJSON)
	}
}

func TestStatusIntervalMinOneMinute(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_STATUS_INTERVAL_MIN", "1")
	if got := statusInterval(); got != time.Minute {
		t.Fatalf("COTE_STATUS_INTERVAL_MIN=1 -> %v, want 1m", got)
	}
	t.Setenv("COTE_STATUS_INTERVAL_MIN", "0")
	if got := statusInterval(); got != time.Minute {
		t.Fatalf("COTE_STATUS_INTERVAL_MIN=0 -> %v, want 1m clamp", got)
	}
}

func TestMapPostToolUseQuestionDone(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	in := []byte(`{"session_id":"sess-q","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":" Which split? ","options":[]}]}}`)

	if err := TouchLastStatus("sess-q", time.Now()); err != nil {
		t.Fatal(err)
	}
	ev, stdout, ok := Map("PostToolUse", in)
	if !ok || stdout != "" || ev.Type != "heartbeat" || ev.HarnessSessionID != "sess-q" ||
		ev.Payload["question_done"] != true || ev.Payload["text"] != "Which split?" {
		t.Fatalf("got ok=%v stdout=%q ev=%+v", ok, stdout, ev)
	}

	// The status reminder still comes when it is due.
	if err := TouchLastStatus("sess-q", time.Now().Add(-6*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, stdout, ok := Map("PostToolUse", in); !ok || stdout != expectedReminderJSON {
		t.Fatalf("overdue: ok=%v stdout=%q", ok, stdout)
	}
}

// The hub closes an answered question by its text, so both hooks must produce the same one.
func TestSeveralQuestionsMatchAfterAnswer(t *testing.T) {
	in := []byte(`{"session_id":"s","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"One?"},{"question":"Two?"}]}}`)
	asked, _, ok1 := Map("PreToolUse", in)
	done, _, ok2 := Map("PostToolUse", in)
	if !ok1 || !ok2 || asked.Payload["text"] != done.Payload["text"] || done.Payload["question_done"] != true {
		t.Errorf("asked %v, answered %v", asked.Payload, done.Payload)
	}
}

// Claude Code also fires PermissionRequest when it opens its question dialog.
// The question is already on the hub; a permission prompt on top would hide it.
func TestQuestionDialogIsNotAPermissionPrompt(t *testing.T) {
	ev, out, ok := Map("PermissionRequest", []byte(`{"session_id":"s","tool_name":"AskUserQuestion","tool_input":{"questions":[{"question":"One?"}]}}`))
	if ok || out != "" {
		t.Errorf("got %+v %q", ev, out)
	}
}

// Each step is a hook in the order Claude Code runs them, with the event the hub should get.
func TestMapKeepsTheBoardTrue(t *testing.T) {
	type step struct{ hook, extra, want string }
	const bash = `,"tool_name":"Bash","tool_input":{"command":"go test"}`
	const sub = `,"agent_id":"agent-1"`
	cases := map[string][]step{
		"a prompt starts a turn": {
			{"Stop", "", "turn.end"},
			{"UserPromptSubmit", `,"prompt":"next task"`, "session.start"},
			{"PostToolBatch", "", ""},
		},
		"a session woken by a message is working again": {
			{"Stop", "", "turn.end"},
			{"PostToolBatch", "", "session.start"},
			{"PostToolBatch", "", ""},
		},
		"a background agent doesn't end the idle state": {
			{"Stop", "", "turn.end"},
			{"PostToolBatch", sub, ""},
			{"PostToolBatch", "", "session.start"},
		},
		"an approved permission": {
			{"PermissionRequest", bash, "permission.request"},
			{"PostToolBatch", "", "heartbeat"},
			{"PostToolBatch", "", ""},
		},
		"another agent's tools don't answer a permission": {
			{"PermissionRequest", bash, "permission.request"},
			{"PostToolBatch", sub, ""},
			{"PostToolBatch", "", "heartbeat"},
		},
		"two agents wait for a permission": {
			{"PermissionRequest", bash, "permission.request"},
			{"PermissionRequest", sub + bash, "permission.request"},
			{"PostToolBatch", "", ""},
			{"PostToolBatch", sub, "heartbeat"},
		},
		"the turn stops on an error": {
			{"StopFailure", `,"error":"rate_limit"`, "error"},
			{"PostToolBatch", "", "session.start"},
		},
		"an agent's error doesn't end the turn": {
			{"StopFailure", sub + `,"error":"rate_limit"`, ""},
		},
		"Esc": {
			{"PermissionRequest", bash, "permission.request"},
			{"Interrupt", `,"source":"user","reason":"stop"`, "turn.end"},
			{"UserPromptSubmit", "", "session.start"},
			{"PostToolBatch", "", ""},
		},
	}
	for name, steps := range cases {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			_ = TouchLastStatus("s-1", time.Now())
			for i, st := range steps {
				ev, stdout, ok := Map(st.hook, []byte(`{"session_id":"s-1"`+st.extra+`}`))
				if stdout != "" {
					t.Errorf("step %d %s wrote %q", i, st.hook, stdout)
				}
				if ok != (st.want != "") || ev.Type != st.want {
					t.Fatalf("step %d %s: got %q (%v), want %q", i, st.hook, ev.Type, ok, st.want)
				}
				if ev.Type == "heartbeat" && ev.Payload["permission_done"] != true {
					t.Errorf("step %d: payload %v", i, ev.Payload)
				}
				if ev.Type == "error" && ev.Payload["text"] != "rate_limit" {
					t.Errorf("step %d: payload %v", i, ev.Payload)
				}
			}
		})
	}
}

// A background agent can still wait for a permission after the main turn has ended.
func TestTurnEndWithAWaitingAgent(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	hook := func(name, extra string) coteclient.Event {
		ev, _, _ := Map(name, []byte(`{"session_id":"s-1","tool_name":"Bash"`+extra+`}`))
		return ev
	}
	const sub = `,"agent_id":"agent-1"`
	hook("PermissionRequest", sub)
	if ev := hook("Stop", ""); ev.Type != "turn.end" || ev.Payload["agents_waiting"] != true {
		t.Errorf("Stop: %+v", ev)
	}
	if ev := hook("PostToolBatch", sub); ev.Payload["permission_done"] != true {
		t.Errorf("the agent went on: %+v", ev)
	}
	if ev := hook("Stop", ""); len(ev.Payload) != 0 {
		t.Errorf("nobody waits: %+v", ev)
	}
	hook("PermissionRequest", "") // the main agent's own prompt is over when its turn is
	if ev := hook("Stop", ""); len(ev.Payload) != 0 {
		t.Errorf("only the main agent waited: %+v", ev)
	}
}

func TestPluginRunsEveryMappedHook(t *testing.T) {
	raw, err := os.ReadFile("plugin/hooks/hooks.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, hook := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse", "PostToolBatch", "Notification", "Stop", "StopFailure", "Interrupt", "SessionEnd"} {
		if !strings.Contains(string(raw), "--from-hook "+hook) {
			t.Errorf("hooks.json doesn't run %s", hook)
		}
	}
}

func TestReminderDoesNotRepeat(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	_ = TouchLastStatus("s-1", time.Now().Add(-10*time.Minute))
	remind := func() bool {
		_, stdout, _ := Map("PostToolUse", []byte(`{"session_id":"s-1","tool_name":"Edit"}`))
		return stdout != ""
	}
	if !remind() {
		t.Fatal("no reminder although a status is due")
	}
	if remind() {
		t.Error("reminded again right away")
	}
	_ = touch(lastReminderPath("s-1"), time.Now().Add(-6*time.Minute))
	if !remind() {
		t.Error("no second reminder after another interval without a status")
	}
}
