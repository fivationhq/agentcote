package cmd

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"agentcote/cli/internal/coteclient"
)

// consoleState is what `cote console` knows: which number means which session,
// the sessions as last reported, and what the owner was last shown. No I/O.
type consoleState struct {
	width    int
	ids      []string // session number n is ids[n-1]; numbers are never reused
	sessions map[string]coteclient.SessionSummary
	shown    map[string]consoleTarget
	alerted  map[string]string // session id -> last request reported by Update
}

// consoleTarget is what a message is meant for: a project, and its open request or "".
type consoleTarget struct{ project, request string }

type consoleSend struct {
	SessionID, ProjectID, RequestID, Kind, Body, Choice, Label string
}

type consoleAct struct {
	Send             *consoleSend
	Show             int
	List, Help, Quit bool
	Say              string
}

// consoleRequest is a session's open question or permission prompt.
type consoleRequest struct {
	id, kind, text string
	choices        []string
	elsewhere      bool // several questions at once, or cut by the hub: only its own terminal has it all
}

const (
	maxBodyUnits     = 4000 // limits of the hub, in UTF-16 units
	maxChoiceUnits   = 500
	maxQuestionUnits = 2000
)

func newConsoleState() *consoleState {
	return &consoleState{width: 120, sessions: map[string]coteclient.SessionSummary{}, shown: map[string]consoleTarget{}, alerted: map[string]string{}}
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// oneLine makes text from the hub safe to print inside a line of our own.
func oneLine(s string) string { return strings.Join(strings.Fields(SanitizePeerText(s)), " ") }

func openRequestOf(s coteclient.SessionSummary) consoleRequest {
	m, _ := s.OpenRequest.(map[string]any)
	str := func(k string) string { v, _ := m[k].(string); return v }
	r := consoleRequest{id: str("id"), kind: str("kind"), text: str("summary")}
	r.elsewhere = utf16Len(r.text) >= maxQuestionUnits
	switch opts := m["options"].(type) {
	case []any:
		for _, o := range opts {
			label, ok := o.(string)
			if !ok {
				r.elsewhere = true
			}
			r.choices = append(r.choices, label)
		}
	case map[string]any:
		r.elsewhere = true
	}
	return r
}

func targetOf(s coteclient.SessionSummary) consoleTarget {
	return consoleTarget{s.ProjectID, openRequestOf(s).id}
}

// Update takes the hub's list and returns the sessions that started to need the owner.
func (c *consoleState) Update(list []coteclient.SessionSummary) (needs []int) {
	list = slices.Clone(list)
	slices.SortStableFunc(list, needsFirst)
	c.sessions = map[string]coteclient.SessionSummary{}
	for _, s := range list {
		if !slices.Contains(c.ids, s.ID) {
			c.ids = append(c.ids, s.ID)
		}
		c.sessions[s.ID] = s
		id := openRequestOf(s).id
		if id != "" && id != c.alerted[s.ID] {
			needs = append(needs, c.number(s.ID))
		}
		c.alerted[s.ID] = id
		// Even if it changes back: the owner may be answering what came in between.
		if was, ok := c.shown[s.ID]; ok && was != targetOf(s) {
			delete(c.shown, s.ID)
		}
	}
	return needs
}

func needsFirst(a, b coteclient.SessionSummary) int {
	rank := func(s coteclient.SessionSummary) int {
		if openRequestOf(s).id != "" {
			return 0
		}
		return 1
	}
	return rank(a) - rank(b)
}

func (c *consoleState) number(id string) int { return slices.Index(c.ids, id) + 1 }

// session finds a session by number; say explains why there is none.
func (c *consoleState) session(n int) (s coteclient.SessionSummary, say string) {
	if n < 1 || n > len(c.ids) {
		return s, fmt.Sprintf("No session %d.", n)
	}
	s, ok := c.sessions[c.ids[n-1]]
	if !ok {
		return s, fmt.Sprintf("Session %d has ended.", n)
	}
	return s, ""
}

func firstText(values ...string) string {
	for _, v := range values {
		if v = oneLine(v); v != "" {
			return v
		}
	}
	return "-"
}

func projectLabel(s coteclient.SessionSummary) string { return firstText(s.ProjectTitle, s.ProjectKey) }
func machineLabel(s coteclient.SessionSummary) string { return firstText(s.NodeLabel, s.Machine) }

func stateLabel(s coteclient.SessionSummary) string {
	if openRequestOf(s).id != "" {
		return "NEEDS YOU"
	}
	if s.State == "needs_you" { // answered, but the session hasn't read that yet
		return "waiting"
	}
	return firstText(s.State)
}

// Table lists the sessions, those that need the owner first. A session without
// a question counts as shown; a question has to be opened, because it may be cut here.
func (c *consoleState) Table(now time.Time) string {
	if len(c.sessions) == 0 {
		return "No active sessions.\n"
	}
	list := make([]coteclient.SessionSummary, 0, len(c.sessions))
	for _, id := range c.ids {
		if s, ok := c.sessions[id]; ok {
			list = append(list, s)
		}
	}
	slices.SortStableFunc(list, needsFirst)
	var b strings.Builder
	for _, s := range list {
		req := openRequestOf(s)
		last := oneLine(s.LastStatus)
		if req.id != "" {
			last = oneLine(req.text)
		} else {
			c.shown[s.ID] = targetOf(s)
		}
		line := fmt.Sprintf("%2d  %-16s %-12s %-14s %-9s %4s  %s", c.number(s.ID), truncateField(projectLabel(s), 16), truncateField(firstText(s.Harness), 12),
			truncateField(machineLabel(s), 14), truncateField(stateLabel(s), 9), truncateField(oneLine(formatSessionAge(s.LastEventAt, now)), 4), last)
		b.WriteString(truncateField(strings.TrimRight(line, " "), c.width) + "\n")
	}
	return b.String()
}

// Detail shows one session in full and marks it as shown.
func (c *consoleState) Detail(n int, now time.Time) string {
	s, say := c.session(n)
	if say != "" {
		return say + "\n"
	}
	c.shown[s.ID] = targetOf(s)
	var b strings.Builder
	fmt.Fprintf(&b, "%s, %s, %s on %s, %s, last report %s ago\n", projectLabel(s), firstText(s.WorkspaceName), firstText(s.Harness),
		machineLabel(s), stateLabel(s), oneLine(formatSessionAge(s.LastEventAt, now)))
	if last := SanitizePeerText(s.LastStatus); strings.TrimSpace(last) != "" {
		b.WriteString("Status: " + indentRest(last) + "\n")
	}
	req := openRequestOf(s)
	if req.id == "" {
		return b.String()
	}
	if req.kind != "question" {
		b.WriteString("Permission: " + indentRest(SanitizePeerText(req.text)) + "\n" + approveElsewhere + "\n")
		return b.String()
	}
	b.WriteString("Question: " + indentRest(SanitizePeerText(req.text)) + "\n")
	for i, choice := range req.choices {
		fmt.Fprintf(&b, "  %d) %s\n", i+1, oneLine(choice))
	}
	if req.elsewhere {
		b.WriteString(answerElsewhere + "\n")
	}
	return b.String()
}

const (
	answerElsewhere  = "Answer this in the session's own terminal."
	approveElsewhere = "Approve this in the session's own terminal."
)

// indentRest keeps later lines of agent text away from the left edge, where the console's own lines start.
func indentRest(s string) string {
	return strings.ReplaceAll(strings.TrimSpace(s), "\n", "\n    ")
}

// Parse says what a typed line means. It never sends anything that doesn't
// match what the owner was last shown.
func (c *consoleState) Parse(line string) consoleAct {
	line = strings.TrimSpace(line)
	switch line {
	case "", "ls":
		return consoleAct{List: true}
	case "?", "help":
		return consoleAct{Help: true}
	case "quit", "exit", "q":
		return consoleAct{Quit: true}
	}
	first, text := line, ""
	if i := strings.IndexAny(line, " \t"); i >= 0 {
		first, text = line[:i], strings.TrimSpace(line[i:])
	}
	if strings.Trim(first, "0123456789") != "" {
		return consoleAct{Say: "Start with a session number, or type ? for help."}
	}
	n, err := strconv.Atoi(first)
	if err != nil {
		return consoleAct{Say: "No session " + truncateField(first, 30) + "."}
	}
	s, say := c.session(n)
	if say != "" {
		return consoleAct{Say: say}
	}
	if text == "" {
		return consoleAct{Show: n}
	}

	req, now := openRequestOf(s), targetOf(s)
	switch {
	case req.id != "" && req.kind != "question":
		return consoleAct{Say: approveElsewhere + " Nothing was sent."}
	case req.elsewhere:
		return consoleAct{Say: answerElsewhere + " Nothing was sent."}
	case s.ModeCap != "control":
		return consoleAct{Say: machineLabel(s) + " only reports and takes no messages. To change that, run there: cote mode set control"}
	}
	if shown, ok := c.shown[s.ID]; !ok || shown != now {
		if req.id != "" {
			return consoleAct{Show: n, Say: fmt.Sprintf("Nothing was sent. Session %d is asking this now:", n)}
		}
		return consoleAct{Show: n, Say: fmt.Sprintf("Nothing was sent. Session %d has changed:", n)}
	}

	send := &consoleSend{SessionID: s.ID, ProjectID: now.project, RequestID: now.request, Kind: "instruct", Body: text, Label: projectLabel(s)}
	if req.id != "" {
		send.Kind = "answer"
		if len(req.choices) > 0 && strings.Trim(text, "0123456789") == "" {
			pick, err := strconv.Atoi(text)
			if err != nil || pick < 1 || pick > len(req.choices) {
				return consoleAct{Say: fmt.Sprintf("Session %d has choices 1 to %d. Nothing was sent.", n, len(req.choices))}
			}
			label := strings.TrimSpace(req.choices[pick-1])
			if label == "" || SanitizePeerText(label) != label || strings.ContainsAny(label, "\n\t") {
				return consoleAct{Say: fmt.Sprintf("Choice %d contains hidden characters. %s", pick, "Answer it in the session's own terminal.")}
			}
			if utf16Len(label) > maxChoiceUnits {
				return consoleAct{Say: fmt.Sprintf("Choice %d is too long to send. %s", pick, "Answer it in the session's own terminal.")}
			}
			send.Body, send.Choice = label, label
		}
	}
	if utf16Len(send.Body) > maxBodyUnits {
		return consoleAct{Say: fmt.Sprintf("That is longer than %d characters. Nothing was sent.", maxBodyUnits)}
	}
	return consoleAct{Send: send}
}
