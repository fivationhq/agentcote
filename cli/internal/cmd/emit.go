package cmd

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentcote/cli/internal/antigravity"
	"agentcote/cli/internal/claudecode"
	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

const (
	emitHTTPTimeout = 2 * time.Second
	emitMaxLogBytes = 1 << 20 // 1 MB
)

// MapClaudeCodeHook maps a Claude Code hook event and its stdin payload into a
// coteclient.Event and optional fixed stdout reminder.
var MapClaudeCodeHook = claudecode.Map

// RecordLastSession stores the latest active session ID for a project key in
// <StateDir>/last-session-<hash> with mode 0600.
func RecordLastSession(projectKey, sessionID string) error {
	if projectKey == "" || sessionID == "" {
		return nil
	}
	path := lastSessionPath(projectKey)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(path, []byte(sessionID+"\n"), 0600); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

// ReadLastSession returns the last recorded session ID for projectKey, or "".
func ReadLastSession(projectKey string) string {
	if projectKey == "" {
		return ""
	}
	data, err := os.ReadFile(lastSessionPath(projectKey))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func lastSessionPath(projectKey string) string {
	sum := sha256.Sum256([]byte(projectKey))
	return filepath.Join(config.StateDir(), "last-session-"+hex.EncodeToString(sum[:8]))
}

func isEmitDisabled() bool {
	if strings.TrimSpace(os.Getenv("COTE_DISABLED")) == "1" ||
		strings.TrimSpace(os.Getenv("COTE_HOOKS_DISABLED")) == "1" {
		return true
	}
	cwd, err := os.Getwd()
	return err == nil && emitDisabledIn(cwd)
}

// emitDisabledIn reports whether a .cote-disable file covers dir.
func emitDisabledIn(dir string) bool {
	for {
		if info, err := os.Stat(filepath.Join(dir, ".cote-disable")); err == nil && !info.IsDir() {
			return true
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

// RunEmit implements `cote emit`. In P0 monitor-only mode it ALWAYS returns 0
// and never writes anything to stdout except a fixed local reminder from a hook.
func RunEmit(args []string, stdin io.Reader, stdout io.Writer) int {
	start := time.Now()

	fs := flag.NewFlagSet("emit", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	harness := fs.String("harness", "", "harness name")
	evType := fs.String("type", "", "event type")
	sessionID := fs.String("session-id", "", "harness session id")
	payloadJSON := fs.String("payload-json", "", "JSON object payload")
	fromHook := fs.String("from-hook", "", "Claude Code hook event name")
	profileFlag := fs.String("profile", "", "profile name")

	for _, a := range args {
		if a == "-h" || a == "--help" {
			fs.SetOutput(stdout)
			setUsage(fs,
				"cote emit [--harness <name>] [--type <event>] [--session-id <id>] [--payload-json <json>] [--from-hook <Event>] [--profile <name>]",
				"Emit a session event to AgentCote. Monitor-only: always exits 0 and never prints errors to stdout.",
				"  cote emit --harness antigravity --type session.start --session-id agy-1\n  cote emit --harness claude-code --from-hook SessionStart",
			)
			fs.Usage()
			return 0
		}
	}

	if isEmitDisabled() {
		debuglog.Logf("emit", "skipped: disabled via env or .cote-disable")
		return 0
	}

	if err := fs.Parse(args); err != nil {
		logEmitError("parse flags: %v", err)
		return 0
	}

	var ev coteclient.Event
	hookCWD := ""
	isAgyHook := *fromHook != "" && strings.EqualFold(strings.TrimSpace(*harness), "antigravity")
	if *fromHook != "" {
		rawIn, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
		if err != nil {
			logEmitError("read hook stdin: %v", err)
			if isAgyHook {
				_, _ = io.WriteString(stdout, "{}")
			}
			return 0
		}
		var mapped coteclient.Event
		var hookOut string
		var ok bool
		if isAgyHook {
			agyIn := antigravity.ParseInput(rawIn)
			hookCWD = antigravity.EffectiveCWD(agyIn)
			mapped, hookOut, ok = antigravity.Map(*fromHook, rawIn)
		} else {
			if MapClaudeCodeHook == nil {
				logEmitError("hook mapper not configured for %q", *fromHook)
				return 0
			}
			mapped, hookOut, ok = MapClaudeCodeHook(*fromHook, rawIn)
		}
		if hookOut != "" {
			_, _ = io.WriteString(stdout, hookOut)
		}
		if !ok {
			return 0
		}
		ev = mapped
	} else {
		if *evType == "" {
			logEmitError("missing --type")
			return 0
		}
		ev = coteclient.Event{
			HarnessSessionID: *sessionID,
			Type:             *evType,
		}
		if strings.TrimSpace(*payloadJSON) != "" {
			var p map[string]any
			if err := json.Unmarshal([]byte(*payloadJSON), &p); err != nil {
				logEmitError("invalid --payload-json: %v", err)
				return 0
			}
			ev.Payload = p
		}
	}

	if deliverEvent(ev, *harness, *profileFlag, hookCWD, start, emitHTTPTimeout) != nil {
		sendHeld(start)
	}
	return 0
}

// delivery is an event that reached the hub, with what is needed to go on talking to it.
type delivery struct {
	client  *coteclient.Client
	token   string
	renew   func() (string, error) // signs in again, for when the token runs out
	reload  func() bool            // reads the local settings again; false if they no longer allow control from this hub and workspace
	profile *config.Profile        // nil in headless mode
	mode    string
	event   coteclient.Event
	result  coteclient.EventResult
}

// deliverEvent sends one event for the project in cwd (default: the current
// folder). It returns nil if the event wasn't delivered; the reason is in the log.
// patience is the time for each request in control mode; in monitor mode it is always 2 seconds.
func deliverEvent(ev coteclient.Event, harness, profileFlag, cwd string, start time.Time, patience time.Duration) *delivery {
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			logEmitError("getwd: %v", err)
			return nil
		}
	}
	if ev.ProjectKey == "" {
		key, err := projectkey.Key(cwd)
		if err != nil {
			logEmitError("project key: %v", err)
			return nil
		}
		ev.ProjectKey = key
	}
	if ev.HarnessSessionID != "" {
		_ = RecordLastSession(ev.ProjectKey, ev.HarnessSessionID)
	}
	if ev.Type == "status" && ev.HarnessSessionID != "" {
		_ = claudecode.TouchLastStatus(ev.HarnessSessionID, time.Now())
	}

	d, _ := sendEvent(ev, harness, profileFlag, cwd, start, patience, "")
	return d
}

// sendEvent makes the requests for deliverEvent. retry is true if the event wasn't
// delivered and it is worth sending it again later. heldFor is empty for a new event, which
// is then held on disk until it has arrived; for a held one it is the only destination allowed.
func sendEvent(ev coteclient.Event, harness, profileFlag, cwd string, start time.Time, patience time.Duration, heldFor string) (d *delivery, retry bool) {
	var held string
	defer func() {
		if held != "" && !retry {
			_ = os.Remove(held)
		}
	}()
	mayGoTo := func(dest string) bool {
		if heldFor != "" {
			return heldFor == dest
		}
		held, ev = holdEvent(heldEvent{ev, harness, profileFlag, cwd, dest})
		return true
	}
	// Each request gets at most 2 seconds, and only what is left of the hook's time. In control
	// mode a hook that waits for the owner may be more patient, but not for a held event.
	limitTime := func(c *coteclient.Client, mode string) {
		if t := timeoutFor(mode, patience); heldFor != "" || t <= emitHTTPTimeout {
			c.SetTimeout(max(min(emitHTTPTimeout, hookDeadline-time.Since(start)), time.Millisecond))
		}
	}

	// Headless / cloud proxy or token mode: zero config/rules/Keychain required.
	if hl := ResolveHeadless(); hl.Active {
		client := newCoteClient(hl.HubURL, timeoutFor(hl.ModeCap, patience), hl.ModeCap)
		ev.Waits = ev.Waits && hl.ModeCap == config.ModeControl
		debuglog.Logf("emit", "headless event=%s harness=%s mode=%s project=%s", ev.Type, harness, hl.ModeCap, ev.ProjectKey)
		// With a proxy, only the proxy knows the node, so a held event could end up at another one.
		if hl.AuthMode != "proxy" && !mayGoTo(heldDest(hl.HubURL, shortHash(hl.Token))) || hl.AuthMode == "proxy" && heldFor != "" {
			return nil, true
		}
		limitTime(client, hl.ModeCap)
		res, err := client.EventFull(hl.Token, ev)
		if err != nil {
			debuglog.Logf("emit", "headless emit error: %v", err)
			logEmitError("headless emit: %v", err)
			return nil, !errors.Is(err, coteclient.ErrRejected)
		}
		same := func() (string, error) { return hl.Token, nil }
		return &delivery{client: client, token: hl.Token, renew: same, reload: func() bool { return true }, mode: hl.ModeCap, event: ev, result: res}, false
	}

	effDir := projectkey.ResolveDir(cwd)
	remote := projectkey.Remote(cwd)

	ruleList, err := rules.LoadDefault()
	if err != nil {
		logEmitError("load rules: %v", err)
		return nil, false
	}
	workspace, ruleStatus, ruleMode := rules.ResolveMatch(ruleList, effDir, remote)
	if ruleStatus != rules.StatusMatched {
		if heldFor != "" {
			// It was sent with other settings, such as a token, and waits for those. Unless the folder is ignored now.
			return nil, ruleStatus != rules.StatusIgnore
		}
		debuglog.Logf("emit", "skipped: rules status=%s cwd=%s", ruleStatus, cwd)
		logEmitError("not enrolled for workspace (rules returned no workspace for %s)", cwd)
		return nil, false
	}

	cfg, err := config.Load()
	if err != nil {
		logEmitError("load config: %v", err)
		return nil, false
	}
	profile, err := cfg.Active(profileFlag)
	if err != nil {
		logEmitError("active profile: %v", err)
		return nil, false
	}

	effMode := rules.EffectiveMode(ruleMode, profile.ModeCap)
	ev.Waits = ev.Waits && effMode == config.ModeControl
	h := strings.TrimSpace(harness)
	if h == "" {
		h = "claude-code"
	}
	node, ok := profile.FindNode(h, workspace)
	if !ok {
		if heldFor != "" {
			return nil, true
		}
		debuglog.Logf("emit", "skipped: not enrolled workspace=%s harness=%s", workspace, h)
		logEmitError("not enrolled for workspace %q (harness %q)", workspace, h)
		return nil, false
	}

	if !mayGoTo(heldDest(profile.HubURL, node.NodeID)) {
		return nil, true
	}
	pw, err := secrets.Load(h + "/" + node.NodeID)
	if err != nil {
		logEmitError("load secret for %s/%s: %v", h, node.NodeID, err)
		return nil, !errors.Is(err, coteclient.ErrRejected)
	}

	client := newCoteClient(profile.HubURL, timeoutFor(effMode, patience), effMode)
	limitTime(client, effMode)
	token, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		debuglog.Logf("emit", "auth failed node=%s err=%v", node.NodeID, err)
		logEmitError("auth node %s: %v", node.NodeID, err)
		return nil, !errors.Is(err, coteclient.ErrRejected)
	}

	renew := func() (string, error) {
		client.InvalidateToken(node.NodeID)
		return client.AuthNodeFor(node.NodeID, node.Identity, pw)
	}
	limitTime(client, effMode)
	res, err := client.EventFull(token, ev)
	if errors.Is(err, coteclient.ErrUnauthorized) && heldFor != "" {
		client.InvalidateToken(node.NodeID) // signs in again next time; there is no time for it now
	} else if errors.Is(err, coteclient.ErrUnauthorized) && time.Since(start) < 1500*time.Millisecond {
		limitTime(client, effMode)
		token, err = renew()
		if err == nil {
			limitTime(client, effMode)
			res, err = client.EventFull(token, ev)
		}
	}
	if err != nil {
		debuglog.Logf("emit", "failed event=%s harness=%s workspace=%s mode=%s err=%v", ev.Type, h, workspace, effMode, err)
		logEmitError("emit event %s: %v", ev.Type, err)
		return nil, !errors.Is(err, coteclient.ErrRejected)
	}
	debuglog.Logf("emit", "ok event=%s harness=%s workspace=%s mode=%s project=%s", ev.Type, h, workspace, effMode, ev.ProjectKey)
	d = &delivery{client: client, token: token, renew: renew, profile: profile, mode: effMode, event: ev, result: res}
	d.reload = func() bool {
		list, err := rules.LoadDefault()
		if err != nil {
			return false
		}
		cfg, err := config.Load()
		if err != nil {
			return false
		}
		if d.profile, err = cfg.Active(profileFlag); err != nil || d.profile.HubURL != profile.HubURL {
			return false
		}
		ws, status, mode := rules.ResolveMatch(list, effDir, remote)
		return status == rules.StatusMatched && ws == workspace && rules.EffectiveMode(mode, d.profile.ModeCap) == config.ModeControl
	}
	return d, false
}

func timeoutFor(mode string, patience time.Duration) time.Duration {
	if mode == config.ModeControl {
		return patience
	}
	return min(patience, emitHTTPTimeout)
}

func logEmitError(format string, args ...any) {
	dir := config.StateDir()
	logPath := filepath.Join(dir, "emit-errors.log")

	if info, err := os.Stat(logPath); err == nil && info.Size() >= emitMaxLogBytes {
		_ = os.Rename(logPath, logPath+".1")
	}

	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	line := fmt.Sprintf("%s %s\n", time.Now().UTC().Format(time.RFC3339), fmt.Sprintf(format, args...))
	_, _ = f.WriteString(line)
}
