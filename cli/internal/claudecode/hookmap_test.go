package claudecode

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"agentcote/cli/internal/config"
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
