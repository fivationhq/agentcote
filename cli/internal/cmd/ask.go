package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"io"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
)

// How `cote ask` waits. The hook's timeout in hooks.json must be longer than askMax.
var (
	askPoll = 2 * time.Second
	askMax  = 10 * time.Minute
	askLost = 10 * time.Second // without a working connection
	askSend = 6 * time.Second  // for reporting the question: the hub sends its alerts before it replies
)

// RunAsk implements `cote ask`, the Claude Code hook for a question. It reports
// the question like `cote emit` does. In control mode, while the owner has a
// console open, it then waits for the answer and hands it to Claude Code. With
// no output Claude Code opens its own dialog. It always returns 0.
func RunAsk(args []string, stdin io.Reader, stdout io.Writer) int {
	start := time.Now()
	fs := flag.NewFlagSet("ask", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	harness := fs.String("harness", "claude-code", "harness name")
	profileFlag := fs.String("profile", "", "profile name")
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fs.SetOutput(stdout)
			setUsage(fs, "cote ask [--harness <name>] [--profile <name>]",
				"Claude Code hook for a question: reports it and, in control mode with a console open, waits for the answer. Always exits 0.",
				"  cote ask --harness claude-code")
			fs.Usage()
			return 0
		}
	}
	if err := fs.Parse(args); err != nil {
		logEmitError("ask: parse flags: %v", err)
		return 0
	}
	if isEmitDisabled() {
		return 0
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		logEmitError("ask: read hook stdin: %v", err)
		return 0
	}
	ev, _, ok := MapClaudeCodeHook("PreToolUse", raw)
	if !ok {
		return 0
	}
	d := deliverEvent(ev, *harness, *profileFlag, "", start, askSend)
	if d == nil || d.mode != config.ModeControl || !d.result.ConsoleOpen || d.result.RequestID == "" {
		return 0
	}
	questions, text, ok := singleQuestion(raw)
	if shown, _ := ev.Payload["text"].(string); !ok || utf16Len(shown) >= maxQuestionUnits {
		return 0 // the console can't answer it either
	}
	res := d.waitForAnswer()
	if res == nil {
		return 0
	}
	fresh, ack := verifyAndRecordLeased(res, d.profile, nil)
	if len(fresh) == 0 {
		return 0 // refused, or delivered before
	}
	answer := fresh[0].Body
	if strings.TrimSpace(answer) == "" {
		answer = fresh[0].Choice
	}
	out, err := hookAnswer(questions, text, answer)
	if err != nil {
		logEmitError("ask: %v", err)
		return 0
	}
	if _, err := stdout.Write(out); err != nil {
		logEmitError("ask: %v", err)
		return 0
	}
	if err := d.client.Ack(d.token, ack, res.LeaseGen); err != nil {
		logEmitError("ask: ack: %v", err)
	}
	debuglog.Logf("ask", "answered request=%s after=%s", d.result.RequestID, time.Since(start).Round(time.Second))
	return 0
}

// waitForAnswer returns the hub's reply that holds the answer, or nil if the session should ask at its own terminal.
func (d *delivery) waitForAnswer() *coteclient.LeaseResult {
	start := time.Now()
	lastReply, last := start, false
	for d.reload() {
		res, err := d.client.LeaseAnswer(d.token, d.event.HarnessSessionID, d.event.ProjectKey, d.result.RequestID)
		if errors.Is(err, coteclient.ErrUnauthorized) {
			if token, rerr := d.renew(); rerr == nil {
				d.token = token
				res, err = d.client.LeaseAnswer(d.token, d.event.HarnessSessionID, d.event.ProjectKey, d.result.RequestID)
			}
		}
		if err == nil {
			lastReply = time.Now()
			for _, m := range res.Messages {
				if m.Kind == "answer" {
					if !d.reload() { // changed while the hub was replying
						return nil
					}
					res.Messages = []coteclient.LeasedMessage{m}
					return res
				}
			}
		}
		if last || time.Since(lastReply) > askLost {
			return nil
		}
		// An answer may have come in just as the wait ends, so check once more.
		last = time.Since(start) > askMax || err == nil && (!res.ConsoleOpen || !res.RequestOpen)
		if !last {
			time.Sleep(askPoll)
		}
	}
	return nil
}

// singleQuestion returns the hook's questions and the text of the only one, both exactly as Claude Code sent them.
func singleQuestion(raw []byte) (questions, text json.RawMessage, ok bool) {
	var in struct {
		ToolInput struct {
			Questions json.RawMessage `json:"questions"`
		} `json:"tool_input"`
	}
	if json.Unmarshal(raw, &in) != nil {
		return nil, nil, false
	}
	var list []struct {
		Question json.RawMessage `json:"question"`
	}
	if json.Unmarshal(in.ToolInput.Questions, &list) != nil || len(list) != 1 || !strings.HasPrefix(string(list[0].Question), `"`) {
		return nil, nil, false
	}
	return in.ToolInput.Questions, list[0].Question, true
}

// hookAnswer is the reply that lets Claude Code go on without opening its dialog.
func hookAnswer(questions, text json.RawMessage, answer string) ([]byte, error) {
	value, err := json.Marshal(answer)
	if err != nil {
		return nil, err
	}
	answers := json.RawMessage("{" + string(text) + ":" + string(value) + "}")
	return json.Marshal(map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":      "PreToolUse",
		"permissionDecision": "allow",
		"updatedInput":       map[string]any{"questions": questions, "answers": answers},
	}})
}
