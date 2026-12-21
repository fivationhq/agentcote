package claudecode

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
)

// ReminderJSON is the fixed, locally generated PostToolUse stdout reminder.
// It never includes server-sourced or tool-sourced text.
const ReminderJSON = `{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"agentcote: a status update is due — run ` + "`cote status \\\"<≤5 lines>\\\"`" + `."}}`

const (
	defaultStatusInterval = 5 * time.Minute
	minStatusIntervalMin  = 1
	maxStatusIntervalMin  = 60
)

type hookInput struct {
	SessionID string          `json:"session_id"`
	AgentID   string          `json:"agent_id"` // set in subagents only
	Error     string          `json:"error"`
	CWD       string          `json:"cwd"`
	ToolName  string          `json:"tool_name"`
	ToolInput json.RawMessage `json:"tool_input"`
}

// Map translates a Claude Code hook event and its stdin JSON into a hub event
// and an optional fixed stdout reminder. No hook other than an overdue
// PostToolUse ever produces stdout.
func Map(event string, stdin []byte) (ev coteclient.Event, stdout string, ok bool) {
	var in hookInput
	if len(stdin) > 0 {
		_ = json.Unmarshal(stdin, &in)
	}

	switch event {
	case "SessionStart":
		clearPaused(in.SessionID)
		if in.SessionID != "" {
			if _, exists := ReadLastStatus(in.SessionID); !exists {
				_ = TouchLastStatus(in.SessionID, time.Now())
			}
		}
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "session.start",
		}, "", true

	case "UserPromptSubmit":
		clearPaused(in.SessionID)
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "session.start",
		}, "", true

	case "Stop":
		setPaused(in.SessionID, "", pausedTurnEnd)
		ev := coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "turn.end",
		}
		if permissionPending(in.SessionID) { // a background agent's: the main one just stopped
			ev.Payload = map[string]any{"agents_waiting": true}
		}
		return ev, "", true

	case "Interrupt":
		clearPaused(in.SessionID)
		setPaused(in.SessionID, "", pausedTurnEnd)
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "turn.end",
		}, "", true

	case "StopFailure":
		if in.AgentID != "" {
			return coteclient.Event{}, "", false
		}
		clearPaused(in.SessionID)
		setPaused(in.SessionID, "", pausedTurnEnd)
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "error",
			Payload:          map[string]any{"text": in.Error},
		}, "", true

	case "PostToolBatch":
		// Runs after every batch of tools, so it reports only what ends a pause.
		switch takePaused(in.SessionID, in.AgentID) {
		case pausedTurnEnd:
			return coteclient.Event{
				HarnessSessionID: in.SessionID,
				Type:             "session.start",
			}, "", true
		case pausedPermission:
			// A heartbeat, because an older hub accepts it and ignores the payload.
			return coteclient.Event{
				HarnessSessionID: in.SessionID,
				Type:             "heartbeat",
				Payload:          map[string]any{"permission_done": true},
			}, "", true
		}
		return coteclient.Event{}, "", false

	case "SessionEnd":
		clearPaused(in.SessionID)
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "session.end",
		}, "", true

	case "PreToolUse":
		if in.ToolName != "AskUserQuestion" {
			return coteclient.Event{}, "", false
		}
		text, opts := extractQuestion(in.ToolInput)
		payload := map[string]any{
			"text":    text,
			"options": opts,
		}
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "question",
			Payload:          payload,
		}, "", true

	case "PermissionRequest":
		// Claude Code's question dialog fires this too; PreToolUse has reported the question.
		if in.ToolName == "AskUserQuestion" {
			return coteclient.Event{}, "", false
		}
		setPaused(in.SessionID, in.AgentID, pausedPermission)
		summary := strings.TrimSpace(in.ToolName)
		if short := shortenJSON(in.ToolInput, 200); short != "" {
			if summary != "" {
				summary += " " + short
			} else {
				summary = short
			}
		}
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "permission.request",
			Payload:          map[string]any{"text": summary},
		}, "", true

	case "Notification":
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "heartbeat",
		}, "", true

	case "PostToolUse":
		reminder := ""
		if in.SessionID != "" && reminderDue(in.SessionID, statusInterval()) {
			reminder = ReminderJSON
			_ = touch(lastReminderPath(in.SessionID), time.Now())
		}
		if in.ToolName != "AskUserQuestion" {
			return coteclient.Event{}, reminder, false
		}
		// The question was answered here, so it is no longer open on the hub.
		// A heartbeat, because an older hub accepts it and ignores the payload.
		text, _ := extractQuestion(in.ToolInput)
		return coteclient.Event{
			HarnessSessionID: in.SessionID,
			Type:             "heartbeat",
			Payload:          map[string]any{"question_done": true, "text": text},
		}, reminder, true

	default:
		return coteclient.Event{}, "", false
	}
}

// Several questions asked together can't be answered from elsewhere: their
// options are only a count, which no dashboard offers as choices.
func extractQuestion(raw json.RawMessage) (string, any) {
	var input struct {
		Questions []struct {
			Question string            `json:"question"`
			Text     string            `json:"text"`
			Options  []json.RawMessage `json:"options"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(raw, &input); err != nil || len(input.Questions) == 0 {
		return "", nil
	}
	var texts []string
	for _, q := range input.Questions {
		text := strings.TrimSpace(q.Question)
		if text == "" {
			text = strings.TrimSpace(q.Text)
		}
		texts = append(texts, text)
	}
	if n := len(texts); n > 1 {
		all := fmt.Sprintf("%d questions. Answer them in the session's own terminal.", n)
		for i, text := range texts {
			all += fmt.Sprintf("\n%d. %s", i+1, text)
		}
		return all, map[string]int{"questions": n}
	}
	q, text := input.Questions[0], texts[0]

	var opts []string
	for _, optRaw := range q.Options {
		var s string
		if err := json.Unmarshal(optRaw, &s); err == nil {
			if trimmed := strings.TrimSpace(s); trimmed != "" {
				opts = append(opts, trimmed)
			}
			continue
		}
		var obj struct {
			Label string `json:"label"`
			Title string `json:"title"`
		}
		if err := json.Unmarshal(optRaw, &obj); err == nil {
			lbl := strings.TrimSpace(obj.Label)
			if lbl == "" {
				lbl = strings.TrimSpace(obj.Title)
			}
			if lbl != "" {
				opts = append(opts, lbl)
			}
		}
	}
	return text, opts
}

func shortenJSON(raw json.RawMessage, maxLen int) string {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s == "{}" {
		return ""
	}
	var compact map[string]any
	if err := json.Unmarshal(raw, &compact); err == nil {
		if b, err := json.Marshal(compact); err == nil {
			s = string(b)
		}
	}
	if len(s) > maxLen {
		return s[:maxLen] + "..."
	}
	return s
}

func statusInterval() time.Duration {
	raw := strings.TrimSpace(os.Getenv("COTE_STATUS_INTERVAL_MIN"))
	if raw == "" {
		raw = strings.TrimSpace(os.Getenv("HUB_STATUS_INTERVAL_MIN"))
	}
	if raw != "" {
		if mins, err := strconv.Atoi(raw); err == nil {
			if mins < minStatusIntervalMin {
				mins = minStatusIntervalMin
			}
			if mins > maxStatusIntervalMin {
				mins = maxStatusIntervalMin
			}
			return time.Duration(mins) * time.Minute
		}
	}
	if data, err := os.ReadFile(filepath.Join(config.StateDir(), "server-interval-min")); err == nil {
		if mins, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && mins > 0 {
			if mins < minStatusIntervalMin {
				mins = minStatusIntervalMin
			}
			if mins > maxStatusIntervalMin {
				mins = maxStatusIntervalMin
			}
			return time.Duration(mins) * time.Minute
		}
	}
	return defaultStatusInterval
}

var safeName = strings.NewReplacer("/", "_", "\\", "_", "..", "_")

func lastStatusPath(sessionID string) string {
	return filepath.Join(config.StateDir(), "last-status-"+safeName.Replace(sessionID))
}

// TouchLastStatus records the last status timestamp for sessionID with mode 0600.
func TouchLastStatus(sessionID string, at time.Time) error {
	if sessionID == "" {
		return nil
	}
	return touch(lastStatusPath(sessionID), at)
}

func touch(path string, at time.Time) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	content := at.UTC().Format(time.RFC3339) + "\n"
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		return err
	}
	if err := os.Chmod(path, 0600); err != nil {
		return err
	}
	return os.Chtimes(path, at, at)
}

// ReadLastStatus returns the recorded last status time for sessionID.
func ReadLastStatus(sessionID string) (time.Time, bool) {
	if sessionID == "" {
		return time.Time{}, false
	}
	return readTouched(lastStatusPath(sessionID))
}

func readTouched(path string) (time.Time, bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return time.Time{}, false
	}
	if t, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data))); err == nil {
		return t, true
	}
	info, err := os.Stat(path)
	if err != nil {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

// reminderDue reports whether an interval has passed since the last status and since
// the last reminder: this runs after every tool, and saying it once is enough.
func reminderDue(sessionID string, interval time.Duration) bool {
	for _, path := range []string{lastStatusPath(sessionID), lastReminderPath(sessionID)} {
		if last, ok := readTouched(path); ok && time.Since(last) < interval {
			return false
		}
	}
	return true
}

func lastReminderPath(sessionID string) string {
	return filepath.Join(config.StateDir(), "last-reminder-"+safeName.Replace(sessionID))
}
