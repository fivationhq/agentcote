package claudecode

import (
	"os"
	"path/filepath"
	"strings"

	"agentcote/cli/internal/config"
)

// A pause is what the board was last told about a session that isn't working:
// its turn ended, or one of its agents waits for a permission. No hook runs when
// you approve, or when a message wakes the session, so the next finished tools end the pause.
const (
	pausedTurnEnd    = "turn-end"
	pausedPermission = "permission"
)

// pausedDir holds one file for each paused agent of a session; "main" is the session itself.
func pausedDir(sessionID string) string {
	return filepath.Join(config.StateDir(), "paused", safeName.Replace(sessionID))
}

func pausedFile(sessionID, agentID string) string {
	if agentID == "" {
		agentID = "main"
	}
	return filepath.Join(pausedDir(sessionID), safeName.Replace(agentID))
}

func setPaused(sessionID, agentID, why string) {
	if sessionID == "" || os.MkdirAll(pausedDir(sessionID), 0700) != nil {
		return
	}
	_ = os.WriteFile(pausedFile(sessionID, agentID), []byte(why), 0600)
}

func clearPaused(sessionID string) {
	if sessionID != "" {
		_ = os.RemoveAll(pausedDir(sessionID))
	}
}

// takePaused ends the agent's pause and returns why it was paused, or "" if the
// board has nothing to correct: no pause, or another agent still waits for a permission.
func takePaused(sessionID, agentID string) string {
	if sessionID == "" {
		return ""
	}
	path := pausedFile(sessionID, agentID)
	raw, err := os.ReadFile(path)
	if err != nil || os.Remove(path) != nil {
		return ""
	}
	why := strings.TrimSpace(string(raw))
	if why == pausedPermission && permissionPending(sessionID) {
		return ""
	}
	return why
}

// permissionPending reports whether an agent of the session waits for a permission.
func permissionPending(sessionID string) bool {
	if sessionID == "" {
		return false
	}
	files, _ := os.ReadDir(pausedDir(sessionID))
	for _, f := range files {
		if why, _ := os.ReadFile(filepath.Join(pausedDir(sessionID), f.Name())); string(why) == pausedPermission {
			return true
		}
	}
	return false
}
