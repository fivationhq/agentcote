package cmd

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
)

// A session's newest event is written to disk before it is sent and removed once the
// hub has it, so an outage or a killed hook doesn't leave the board wrong for good.
// Older events are dropped: only the newest one decides the session's state.
const (
	heldInFlight = 10 * time.Second // a younger file may still be on its way from its own hook
	heldMax      = 7 * 24 * time.Hour
	heldBudget   = time.Second // start no further request after this, so that hooks stay under 3 seconds
)

type heldEvent struct {
	Event   coteclient.Event `json:"event"`
	Harness string           `json:"harness"`
	Profile string           `json:"profile"`
	CWD     string           `json:"cwd"`
}

func heldDir() string { return filepath.Join(config.StateDir(), "held") }

func heldPath(sessionID string) string {
	sum := sha256.Sum256([]byte(sessionID))
	return filepath.Join(heldDir(), hex.EncodeToString(sum[:8])+".json")
}

// holdEvent stores ev and returns what release needs. A plain heartbeat isn't stored,
// because it says nothing about the session's state.
func holdEvent(ev coteclient.Event, harness, profile, cwd string) []byte {
	if ev.HarnessSessionID == "" || ev.Type == "heartbeat" && len(ev.Payload) == 0 {
		return nil
	}
	raw, err := json.Marshal(heldEvent{ev, harness, profile, cwd})
	if err != nil || os.MkdirAll(heldDir(), 0700) != nil {
		return nil
	}
	// Written under another name first: another hook may be reading.
	tmp, err := os.CreateTemp(heldDir(), "new-")
	if err != nil {
		return nil
	}
	_, err = tmp.Write(raw)
	if cerr := tmp.Close(); err != nil || cerr != nil || os.Rename(tmp.Name(), heldPath(ev.HarnessSessionID)) != nil {
		_ = os.Remove(tmp.Name())
		return nil
	}
	return raw
}

// release removes a held event, unless the session has a newer one by now.
func release(sessionID string, raw []byte) {
	path := heldPath(sessionID)
	if now, err := os.ReadFile(path); err == nil && bytes.Equal(now, raw) {
		_ = os.Remove(path)
	}
}

// sendHeld delivers what earlier hooks couldn't, oldest first. Call it when the hub has just answered.
// ponytail: if a session reports something new during the request for its held event, the
// two can arrive in the wrong order; its next event corrects that.
func sendHeld(start time.Time) {
	files, _ := filepath.Glob(filepath.Join(heldDir(), "*.json"))
	if len(files) == 0 || !lockHeld() {
		return
	}
	defer func() { _ = os.Remove(heldLock()) }()

	type entry struct {
		path string
		at   time.Time
	}
	var due []entry
	for _, path := range files {
		if info, err := os.Stat(path); err == nil && time.Since(info.ModTime()) >= heldInFlight {
			due = append(due, entry{path, info.ModTime()})
		}
	}
	sort.Slice(due, func(i, j int) bool { return due[i].at.Before(due[j].at) })
	for _, e := range due {
		if time.Since(start) > heldBudget {
			return
		}
		raw, err := os.ReadFile(e.path)
		if err != nil {
			continue
		}
		var h heldEvent
		if json.Unmarshal(raw, &h) != nil || time.Since(e.at) > heldMax || emitDisabledIn(h.CWD) {
			_ = os.Remove(e.path)
			continue
		}
		if _, retry := sendEvent(h.Event, h.Harness, h.Profile, h.CWD, start, emitHTTPTimeout); !retry {
			debuglog.Logf("emit", "held event=%s is done", h.Event.Type)
			release(h.Event.HarnessSessionID, raw)
		}
	}
}

func heldLock() string { return filepath.Join(heldDir(), "lock") }

// lockHeld lets one hook at a time send held events, or a question could arrive twice.
func lockHeld() bool {
	f, err := os.OpenFile(heldLock(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if info, serr := os.Stat(heldLock()); serr == nil && time.Since(info.ModTime()) > heldInFlight {
			_ = os.Remove(heldLock()) // its hook was killed; the next one sends
		}
		return false
	}
	return f.Close() == nil
}
