package antigravity

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"agentcote/cli/internal/claudecode"
	"agentcote/cli/internal/config"
)

func TestMapAntigravityEvents(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())

	// SessionStart
	ev, out, ok := Map("SessionStart", []byte(`{"conversationId":"agy-1","cwd":"/tmp/demo"}`))
	if !ok || ev.Type != "session.start" || ev.HarnessSessionID != "agy-1" || out != "{}" {
		t.Fatalf("SessionStart mismatch: ev=%+v out=%q ok=%v", ev, out, ok)
	}

	// PreToolUse ask_question
	qIn := []byte(`{
		"conversationId": "agy-1",
		"toolCall": {
			"name": "ask_question",
			"args": {
				"questions": [{"question": "Ship now?", "options": ["Yes", "Wait"]}]
			}
		}
	}`)
	ev, out, ok = Map("PreToolUse", qIn)
	if !ok || ev.Type != "question" || out != "{}" {
		t.Fatalf("PreToolUse ask_question mismatch: ev=%+v out=%q ok=%v", ev, out, ok)
	}
	if got, _ := ev.Payload["text"].(string); got != "Ship now?" {
		t.Fatalf("question text = %q", got)
	}
	if opts, _ := ev.Payload["options"].([]string); !reflect.DeepEqual(opts, []string{"Yes", "Wait"}) {
		t.Fatalf("question options = %#v", opts)
	}

	// PreToolUse unrelated tool -> ignored
	if _, out, ok := Map("PreToolUse", []byte(`{"conversationId":"agy-1","toolCall":{"name":"read_file"}}`)); ok || out != "{}" {
		t.Fatalf("expected non-question PreToolUse ignored, got ok=%v out=%q", ok, out)
	}

	// PreInvocation not due yet at invocationNum=0 -> flips session to working ("session.start") with {}
	ev, out, ok = Map("PreInvocation", []byte(`{"conversationId":"agy-1","invocationNum":0}`))
	if !ok || ev.Type != "session.start" || out != "{}" {
		t.Fatalf("expected session.start + {} when fresh, got ev=%+v ok=%v out=%q", ev, ok, out)
	}

	// Make status overdue (> 5m) -> reminder + session.start only when invocationNum == 0
	if err := claudecode.TouchLastStatus("agy-1", time.Now().Add(-6*time.Minute)); err != nil {
		t.Fatalf("TouchLastStatus: %v", err)
	}
	if _, out, ok := Map("PreInvocation", []byte(`{"conversationId":"agy-1","invocationNum":2}`)); ok || out != "{}" {
		t.Fatalf("expected no event/reminder on invocationNum > 0, got ok=%v out=%q", ok, out)
	}
	ev, out, ok = Map("PreInvocation", []byte(`{"conversationId":"agy-1","invocationNum":0}`))
	if !ok || ev.Type != "session.start" || out != ReminderJSON {
		t.Fatalf("expected session.start + ReminderJSON on overdue invocationNum=0, got ev=%+v ok=%v out=%q", ev, ok, out)
	}

	// Server-cached interval (15 min) suppresses reminder at 6m while still emitting session.start
	if err := os.WriteFile(filepath.Join(config.StateDir(), "server-interval-min"), []byte("15\n"), 0600); err != nil {
		t.Fatalf("write server-interval-min: %v", err)
	}
	ev, out, ok = Map("PreInvocation", []byte(`{"conversationId":"agy-1","invocationNum":0}`))
	if !ok || ev.Type != "session.start" || out != "{}" {
		t.Fatalf("expected server-cached 15m interval to suppress 6m reminder while emitting session.start, got ev=%+v ok=%v out=%q", ev, ok, out)
	}

	// Stop normal -> turn.end; Stop ERROR -> error
	ev, out, ok = Map("Stop", []byte(`{"conversationId":"agy-1","terminationReason":"NO_TOOL_CALL"}`))
	if !ok || ev.Type != "turn.end" || out != "{}" {
		t.Fatalf("Stop normal mismatch: ev=%+v out=%q ok=%v", ev, out, ok)
	}
	ev, out, ok = Map("Stop", []byte(`{"conversationId":"agy-1","terminationReason":"ERROR","error":"boom"}`))
	if !ok || ev.Type != "error" || ev.Payload["text"] != "boom" || out != "{}" {
		t.Fatalf("Stop error mismatch: ev=%+v out=%q ok=%v", ev, out, ok)
	}
}

func TestInstallMergeDisableUninstall(t *testing.T) {
	tmp := t.TempDir()
	hooksFile := filepath.Join(tmp, "hooks.json")
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", hooksFile)

	// Seed existing user hook
	if err := os.WriteFile(hooksFile, []byte(`{"custom-lint":{"enabled":true}}`), 0644); err != nil {
		t.Fatalf("seed hooks.json: %v", err)
	}

	if err := Install(); err != nil {
		t.Fatalf("Install: %v", err)
	}
	if !IsInstalled() {
		t.Fatal("expected IsInstalled=true after Install")
	}
	m, err := readHooksMap(hooksFile)
	if err != nil {
		t.Fatalf("readHooksMap: %v", err)
	}
	if _, ok := m["custom-lint"]; !ok {
		t.Fatal("expected existing custom-lint hook preserved")
	}

	if err := Disable(); err != nil {
		t.Fatalf("Disable: %v", err)
	}
	if IsInstalled() {
		t.Fatal("expected IsInstalled=false after Disable")
	}

	if err := Uninstall(); err != nil {
		t.Fatalf("Uninstall: %v", err)
	}
	m, _ = readHooksMap(hooksFile)
	if _, ok := m["agentcote"]; ok {
		t.Fatal("expected agentcote key removed on Uninstall")
	}
	if _, ok := m["custom-lint"]; !ok {
		t.Fatal("expected custom-lint still preserved after Uninstall")
	}
}
