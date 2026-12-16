package antigravity

import (
	"encoding/json"
	"testing"

	"agentcote/cli/internal/claudecode"
)

// Both harnesses reject hook stdout that is not valid JSON.
func TestReminderJSONIsValid(t *testing.T) {
	for name, s := range map[string]string{"claude-code": claudecode.ReminderJSON, "antigravity": ReminderJSON} {
		if !json.Valid([]byte(s)) {
			t.Errorf("%s ReminderJSON is not valid JSON: %s", name, s)
		}
	}
}
