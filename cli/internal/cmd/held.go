package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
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
	heldBudget   = 2 * time.Second         // a hook starts no further event after this
	hookDeadline = 2800 * time.Millisecond // and has this long in all, to stay within 3 seconds
)

type heldEvent struct {
	Event   coteclient.Event `json:"event"`
	Harness string           `json:"harness"`
	Profile string           `json:"profile"`
	CWD     string           `json:"cwd"`
	Dest    string           `json:"dest"` // the hub and node it was meant for
}

func heldDir() string { return filepath.Join(config.StateDir(), "held") }

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// heldDest names the hub and node an event is for.
func heldDest(hubURL, node string) string { return hubURL + " " + node }

// heldKey starts the names of a session's files. In another workspace it is another session for the hub.
func heldKey(sessionID, dest string) string { return shortHash(sessionID + " " + dest) }

// heldFiles returns the session's held events for that destination, oldest first.
func heldFiles(sessionID, dest string) []string {
	files, _ := filepath.Glob(filepath.Join(heldDir(), heldKey(sessionID, dest)+"-*.json"))
	sort.Strings(files)
	return files
}

func removeFiles(files []string) {
	for _, f := range files {
		_ = os.Remove(f)
	}
}

// saysNothing is true for a plain heartbeat: it doesn't change what the board shows.
func saysNothing(ev coteclient.Event) bool {
	return ev.HarnessSessionID == "" || ev.Type == "heartbeat" && len(ev.Payload) == 0
}

// holdEvent stores an event in place of the session's older ones. It returns its file, or "",
// and the event to send, which includes what the hub still has to learn from the older ones.
func holdEvent(h heldEvent) (string, coteclient.Event) {
	if saysNothing(h.Event) || os.MkdirAll(heldDir(), 0700) != nil {
		return "", h.Event
	}
	older := heldFiles(h.Event.HarnessSessionID, h.Dest)
	if len(older) > 0 {
		last, ok := readHeld(older[len(older)-1])
		switch {
		case !ok:
		case h.Event.Type == "heartbeat" && last.Event.Type == "heartbeat":
			// "This question is answered" and "that permission is given" are both still true.
			both := last.Event.Payload
			for k, v := range h.Event.Payload {
				both[k] = v
			}
			h.Event.Payload = both
		case h.Event.Payload["agents_waiting"] == true && last.Event.Type == "permission.request":
			// The turn ended, but the hub hasn't heard yet what the background agent waits for.
			h.Event = last.Event
		}
	}
	raw, err := json.Marshal(h)
	if err != nil {
		return "", h.Event
	}
	path := filepath.Join(heldDir(), fmt.Sprintf("%s-%019d.json", heldKey(h.Event.HarnessSessionID, h.Dest), time.Now().UnixNano()))
	// Written under another name first: another hook may be reading.
	if os.WriteFile(path+".new", raw, 0600) != nil || os.Rename(path+".new", path) != nil {
		_ = os.Remove(path + ".new")
		return "", h.Event
	}
	removeFiles(older)
	return path, h.Event
}

func readHeld(path string) (h heldEvent, ok bool) {
	raw, err := os.ReadFile(path)
	return h, err == nil && json.Unmarshal(raw, &h) == nil
}

// sendHeld delivers what earlier hooks couldn't, oldest first. Call it when the hub has just answered.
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
		h, ok := readHeld(e.path)
		if !ok || h.Dest == "" || time.Since(e.at) > heldMax || emitDisabledIn(h.CWD) {
			_ = os.Remove(e.path)
			continue
		}
		// The hub ignores it if it has newer news of the session.
		h.Event.HeldMS = time.Since(e.at).Milliseconds()
		if _, retry := sendEvent(h.Event, h.Harness, h.Profile, h.CWD, start, 0, h.Dest); !retry {
			debuglog.Logf("emit", "held event=%s is done", h.Event.Type)
			_ = os.Remove(e.path)
		}
	}
}

func heldLock() string { return filepath.Join(heldDir(), "lock") }

// lockHeld lets one hook at a time send held events.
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
