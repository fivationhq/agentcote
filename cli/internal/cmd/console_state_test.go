package cmd

import (
	"slices"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/coteclient"
)

func openReq(id, kind, text string, options ...any) map[string]any {
	return map[string]any{"id": id, "kind": kind, "summary": text, "options": options}
}

func sess(id string, open any) coteclient.SessionSummary {
	s := coteclient.SessionSummary{ID: id, ProjectID: "p-" + id, ProjectTitle: "demo-" + id, WorkspaceName: "Acme",
		Harness: "claude-code", Machine: "workstation-a", ModeCap: "control", State: "idle", LastStatus: "Guide updated"}
	if open != nil {
		s.State, s.OpenRequest = "needs_you", open
	}
	return s
}

func TestConsoleParse(t *testing.T) {
	three := openReq("r1", "question", "Which split?", "Held-out", "Validation", "Both")
	many := map[string]any{"id": "r1", "kind": "question", "summary": "3 questions", "options": map[string]any{"questions": 3.0}}
	monitor := sess("b", nil)
	monitor.ModeCap = "monitor"
	answer := func(body, choice string) *consoleSend {
		return &consoleSend{SessionID: "a", ProjectID: "p-a", RequestID: "r1", Kind: "answer", Body: body, Choice: choice, Label: "demo-a"}
	}
	cases := []struct {
		name  string
		shown []coteclient.SessionSummary // what the owner looked at
		now   []coteclient.SessionSummary // what the hub reported since (nil: the same)
		skip  bool                        // the owner never opened session 1
		line  string
		want  consoleAct
	}{
		{name: "empty", line: "  ", want: consoleAct{List: true}},
		{name: "ls", line: "ls", want: consoleAct{List: true}},
		{name: "help", line: "?", want: consoleAct{Help: true}},
		{name: "quit", line: "quit", want: consoleAct{Quit: true}},
		{name: "not a command", line: "hello there", want: consoleAct{Say: "Start with a session number, or type ? for help."}},
		{name: "show", shown: []coteclient.SessionSummary{sess("a", nil)}, line: "1", want: consoleAct{Show: 1}},
		{name: "unknown", shown: []coteclient.SessionSummary{sess("a", nil)}, line: "9 go", want: consoleAct{Say: "No session 9."}},
		{name: "huge number", line: "99999999999999999999 go", want: consoleAct{Say: "No session 99999999999999999999."}},
		{name: "ended", shown: []coteclient.SessionSummary{sess("a", nil)}, now: []coteclient.SessionSummary{}, line: "1 go", want: consoleAct{Say: "Session 1 has ended."}},
		{name: "choice", shown: []coteclient.SessionSummary{sess("a", three)}, line: "1 2", want: consoleAct{Send: answer("Validation", "Validation")}},
		{name: "not a choice", shown: []coteclient.SessionSummary{sess("a", three)}, line: "1 5", want: consoleAct{Say: "Session 1 has choices 1 to 3. Nothing was sent."}},
		{name: "zero", shown: []coteclient.SessionSummary{sess("a", three)}, line: "1 0", want: consoleAct{Say: "Session 1 has choices 1 to 3. Nothing was sent."}},
		{name: "number without choices", shown: []coteclient.SessionSummary{sess("a", openReq("r1", "question", "How many?"))}, line: "1 5", want: consoleAct{Send: answer("5", "")}},
		{name: "free text", shown: []coteclient.SessionSummary{sess("a", three)}, line: "1  2 of them, please ", want: consoleAct{Send: answer("2 of them, please", "")}},
		{name: "question never opened", shown: []coteclient.SessionSummary{sess("a", three)}, skip: true, line: "1 2", want: consoleAct{Show: 1, Say: "Nothing was sent. Session 1 is asking this now:"}},
		{name: "question replaced", shown: []coteclient.SessionSummary{sess("a", three)}, now: []coteclient.SessionSummary{sess("a", openReq("r2", "question", "Delete it?"))}, line: "1 yes", want: consoleAct{Show: 1, Say: "Nothing was sent. Session 1 is asking this now:"}},
		{name: "question gone", shown: []coteclient.SessionSummary{sess("a", three)}, now: []coteclient.SessionSummary{sess("a", nil)}, line: "1 yes", want: consoleAct{Show: 1, Say: "Nothing was sent. Session 1 has changed:"}},
		{name: "instruction", shown: []coteclient.SessionSummary{sess("a", nil)}, line: "1 Add tests", want: consoleAct{Send: &consoleSend{SessionID: "a", ProjectID: "p-a", Kind: "instruct", Body: "Add tests", Label: "demo-a"}}},
		{name: "several questions", shown: []coteclient.SessionSummary{sess("a", many)}, line: "1 yes", want: consoleAct{Say: "Answer this in the session's own terminal. Nothing was sent."}},
		{name: "cut question", shown: []coteclient.SessionSummary{sess("a", openReq("r1", "question", strings.Repeat("a", 2000)))}, line: "1 yes", want: consoleAct{Say: "Answer this in the session's own terminal. Nothing was sent."}},
		{name: "permission", shown: []coteclient.SessionSummary{sess("a", openReq("r1", "permission", "Bash rm"))}, line: "1 yes", want: consoleAct{Say: "Approve this in the session's own terminal. Nothing was sent."}},
		{name: "monitor", shown: []coteclient.SessionSummary{monitor}, line: "1 go", want: consoleAct{Say: "workstation-a only reports and takes no messages. To change that, run there: cote mode set control"}},
		{name: "too long", shown: []coteclient.SessionSummary{sess("a", nil)}, line: "1 " + strings.Repeat("😀", 2001), want: consoleAct{Say: "That is longer than 4000 characters. Nothing was sent."}},
		{name: "choice too long", shown: []coteclient.SessionSummary{sess("a", openReq("r1", "question", "Which?", strings.Repeat("x", 501)))}, line: "1 1", want: consoleAct{Say: "Choice 1 is too long to send. Answer it in the session's own terminal."}},
		{name: "choice with two spaces", shown: []coteclient.SessionSummary{sess("a", openReq("r1", "question", "Which?", "a  b"))}, line: "1 1", want: consoleAct{Send: answer("a  b", "a  b")}},
		{name: "choice with hidden characters", shown: []coteclient.SessionSummary{sess("a", openReq("r1", "question", "Which?", "ok", "no\u202epe"))}, line: "1 2", want: consoleAct{Say: "Choice 2 contains hidden characters. Answer it in the session's own terminal."}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newConsoleState()
			c.Update(tc.shown)
			c.Table(time.Now())
			if !tc.skip && len(tc.shown) > 0 {
				c.Detail(1, time.Now())
			}
			if tc.now != nil {
				c.Update(tc.now)
			}
			got := c.Parse(tc.line)
			if (got.Send == nil) != (tc.want.Send == nil) || got.Send != nil && *got.Send != *tc.want.Send {
				t.Fatalf("send = %+v, want %+v (said %q)", got.Send, tc.want.Send, got.Say)
			}
			got.Send, tc.want.Send = nil, nil
			if got != tc.want {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestConsoleChangedProjectNeedsANewLook(t *testing.T) {
	c := newConsoleState()
	c.Update([]coteclient.SessionSummary{sess("a", nil)})
	c.Table(time.Now())
	moved := sess("a", nil)
	moved.ProjectID = "p-other"
	c.Update([]coteclient.SessionSummary{moved})
	if got := c.Parse("1 go"); got.Send != nil || got.Show != 1 || got.Say != "Nothing was sent. Session 1 has changed:" {
		t.Fatalf("got %+v", got)
	}
}

func TestConsoleNumbersStay(t *testing.T) {
	c := newConsoleState()
	a, b, d := sess("a", nil), sess("b", openReq("r1", "question", "Q?")), sess("d", nil)
	c.Update([]coteclient.SessionSummary{a, b}) // b needs the owner, so it comes first
	c.Update([]coteclient.SessionSummary{d, a}) // b ends, d is new
	c.Update([]coteclient.SessionSummary{b, d, a})
	for n, want := range map[int]string{1: "demo-b", 2: "demo-a", 3: "demo-d"} {
		if got := c.Detail(n, time.Now()); !strings.HasPrefix(got, want+",") {
			t.Errorf("session %d: %q, want %s", n, got, want)
		}
	}
}

func TestConsoleNeedsOnlyOnChange(t *testing.T) {
	c := newConsoleState()
	for i, step := range []struct {
		open any
		want []int
	}{
		{nil, nil},
		{openReq("r1", "question", "First?"), []int{1}},
		{openReq("r1", "question", "First?"), nil},
		{openReq("r2", "question", "Second?"), []int{1}},
		{nil, nil},
		{openReq("r3", "permission", "Bash ls"), []int{1}},
	} {
		if got := c.Update([]coteclient.SessionSummary{sess("a", step.open)}); !slices.Equal(got, step.want) {
			t.Errorf("step %d: %v, want %v", i, got, step.want)
		}
	}
}

func TestConsoleTextIsClean(t *testing.T) {
	evil := "x\x1b[2J\x1b]0;t\x07\u009b1A\u202ey\r\n > 1 2"
	s := coteclient.SessionSummary{ID: "a", ProjectTitle: evil, WorkspaceName: evil, Harness: evil, NodeLabel: evil, State: evil,
		ModeCap: "control", LastStatus: evil, LastEventAt: evil, OpenRequest: openReq("r1", "question", evil, evil, "ok")}
	c := newConsoleState()
	c.width = 80
	c.Update([]coteclient.SessionSummary{s})
	table, detail := c.Table(time.Now()), c.Detail(1, time.Now())
	for name, out := range map[string]string{"table": table, "detail": detail} {
		if strings.ContainsAny(out, "\x1b\x07\u009b\u202e\r") {
			t.Errorf("%s has control codes: %q", name, out)
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.HasPrefix(line, " > ") || strings.HasPrefix(line, "> ") {
				t.Errorf("%s: agent text can look like the prompt: %q", name, out)
			}
		}
	}
	for _, line := range strings.Split(strings.TrimRight(table, "\n"), "\n") {
		if n := len([]rune(line)); n > 80 {
			t.Errorf("table line is %d wide: %q", n, line)
		}
	}
}

func TestConsoleDetailIsNeverCut(t *testing.T) {
	long := strings.Repeat("word ", 300) + "end"
	c := newConsoleState()
	c.width = 40
	c.Update([]coteclient.SessionSummary{sess("a", openReq("r1", "question", long, long, "Both"))})
	if got := c.Detail(1, time.Now()); strings.Count(got, "end") != 2 || !strings.Contains(got, "2) Both") {
		t.Fatalf("cut: %q", got)
	}
}

func TestConsoleStateNames(t *testing.T) {
	c := newConsoleState()
	stale := sess("b", nil)
	stale.State = "needs_you" // but nothing is open
	c.Update([]coteclient.SessionSummary{sess("a", openReq("r1", "question", "Q?")), stale})
	table := c.Table(time.Now())
	if !strings.Contains(table, "NEEDS YOU") || !strings.Contains(table, "waiting") || strings.Contains(table, "needs_you") {
		t.Fatalf("table: %q", table)
	}
}

// A question that came and went leaves the session as it was shown before, but
// the owner may be answering that question.
func TestConsoleQuestionThatCameAndWent(t *testing.T) {
	c := newConsoleState()
	idle := []coteclient.SessionSummary{sess("a", nil)}
	c.Update(idle)
	c.Table(time.Now())
	c.Update([]coteclient.SessionSummary{sess("a", openReq("r1", "question", "Delete it?"))})
	c.Update(idle)
	if act := c.Parse("1 yes"); act.Send != nil || act.Show != 1 {
		t.Fatalf("got %+v", act)
	}
	c.Detail(1, time.Now())
	if act := c.Parse("1 yes"); act.Send == nil {
		t.Fatalf("after a new look: %+v", act)
	}
}
