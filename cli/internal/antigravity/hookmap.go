package antigravity

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"agentcote/cli/internal/claudecode"
	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
)

// ReminderJSON is the fixed, locally generated PreInvocation stdout reminder
// matching Antigravity's strict PreInvocationHookResult protojson schema.
const ReminderJSON = `{"injectSteps":[{"systemMessage":{"systemMessage":"agentcote: a status update is due — run ` + "`cote status \\\"<≤5 lines>\\\"`" + `."}}]}`

const (
	defaultStatusInterval = 5 * time.Minute
	minStatusIntervalMin  = 1
	maxStatusIntervalMin  = 60
)

// HookInput captures the camelCase fields Antigravity sends on stdin to hooks.json commands.
type HookInput struct {
	ConversationID     string   `json:"conversationId"`
	CWD                string   `json:"cwd"`
	WorkspacePaths     []string `json:"workspacePaths"`
	InvocationNum      int      `json:"invocationNum"`
	TerminationReason  string   `json:"terminationReason"`
	Error              string   `json:"error"`
	ContinuationActive bool     `json:"continuationActive"`
	ToolCall           *struct {
		ID   string          `json:"id"`
		Name string          `json:"name"`
		Args json.RawMessage `json:"args"`
	} `json:"toolCall"`
}

// ParseInput decodes an Antigravity hook stdin payload.
func ParseInput(stdin []byte) HookInput {
	var in HookInput
	if len(stdin) > 0 {
		_ = json.Unmarshal(stdin, &in)
	}
	return in
}

// EffectiveCWD returns the working directory reported by the Antigravity hook,
// falling back to the first workspacePath if cwd is empty.
func EffectiveCWD(in HookInput) string {
	if s := strings.TrimSpace(in.CWD); s != "" {
		return s
	}
	for _, p := range in.WorkspacePaths {
		if s := strings.TrimSpace(p); s != "" {
			return s
		}
	}
	return ""
}

// Map translates an Antigravity hooks.json event and its camelCase stdin JSON
// into a hub event and valid protojson stdout.
func Map(event string, stdin []byte) (ev coteclient.Event, stdout string, ok bool) {
	in := ParseInput(stdin)
	sid := strings.TrimSpace(in.ConversationID)

	switch event {
	case "SessionStart":
		if sid != "" {
			if _, exists := claudecode.ReadLastStatus(sid); !exists {
				_ = claudecode.TouchLastStatus(sid, time.Now())
			}
		}
		return coteclient.Event{
			HarnessSessionID: sid,
			Type:             "session.start",
		}, "{}", true

	case "PreToolUse":
		if in.ToolCall == nil || in.ToolCall.Name != "ask_question" {
			return coteclient.Event{}, "{}", false
		}
		text, opts := extractQuestion(in.ToolCall.Args)
		return coteclient.Event{
			HarnessSessionID: sid,
			Type:             "question",
			Payload: map[string]any{
				"text":    text,
				"options": opts,
			},
		}, "{}", true

	case "PreInvocation":
		// Gate both state transition and reminders to invocationNum == 0 so an idle
		// session flips back to "working" immediately on a new turn without mid-turn spam.
		if in.InvocationNum == 0 {
			ev := coteclient.Event{
				HarnessSessionID: sid,
				Type:             "session.start",
			}
			if sid != "" && statusDue(sid, EffectiveStatusInterval()) {
				return ev, ReminderJSON, true
			}
			return ev, "{}", true
		}
		return coteclient.Event{}, "{}", false

	case "Stop":
		if strings.EqualFold(strings.TrimSpace(in.TerminationReason), "ERROR") {
			return coteclient.Event{
				HarnessSessionID: sid,
				Type:             "error",
				Payload: map[string]any{
					"text": strings.TrimSpace(in.Error),
				},
			}, "{}", true
		}
		return coteclient.Event{
			HarnessSessionID: sid,
			Type:             "turn.end",
		}, "{}", true

	default:
		return coteclient.Event{}, "{}", false
	}
}

func extractQuestion(raw json.RawMessage) (string, []string) {
	var input struct {
		Questions []struct {
			Question string            `json:"question"`
			Options  []json.RawMessage `json:"options"`
		} `json:"questions"`
	}
	if err := json.Unmarshal(raw, &input); err != nil || len(input.Questions) == 0 {
		return "", nil
	}
	q := input.Questions[0]
	text := strings.TrimSpace(q.Question)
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

// EffectiveStatusInterval resolves the status reminder interval with precedence:
// COTE_STATUS_INTERVAL_MIN env -> server-cached interval -> default 5 min.
func EffectiveStatusInterval() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("COTE_STATUS_INTERVAL_MIN")); raw != "" {
		if mins, err := strconv.Atoi(raw); err == nil {
			return clampInterval(mins)
		}
	}
	if raw := strings.TrimSpace(os.Getenv("HUB_STATUS_INTERVAL_MIN")); raw != "" {
		if mins, err := strconv.Atoi(raw); err == nil {
			return clampInterval(mins)
		}
	}
	if data, err := os.ReadFile(filepath.Join(config.StateDir(), "server-interval-min")); err == nil {
		if mins, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && mins > 0 {
			return clampInterval(mins)
		}
	}
	return defaultStatusInterval
}

func clampInterval(mins int) time.Duration {
	if mins < minStatusIntervalMin {
		mins = minStatusIntervalMin
	}
	if mins > maxStatusIntervalMin {
		mins = maxStatusIntervalMin
	}
	return time.Duration(mins) * time.Minute
}

func statusDue(sessionID string, interval time.Duration) bool {
	last, ok := claudecode.ReadLastStatus(sessionID)
	if !ok {
		return true
	}
	return time.Since(last) >= interval
}
