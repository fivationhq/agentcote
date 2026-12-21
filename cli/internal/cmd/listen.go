package cmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
)

const listenPollFallbackInterval = 30 * time.Second

// RunListen implements `cote listen [--harness H] [--session-id S] [--rewake] [--from-stop-hook] [--profile P]`.
func RunListen(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fromStopHook := false
	for _, a := range args {
		if a == "--from-stop-hook" || a == "-from-stop-hook" {
			fromStopHook = true
			break
		}
	}

	fs := flag.NewFlagSet("listen", flag.ContinueOnError)
	if fromStopHook {
		fs.SetOutput(io.Discard)
	} else {
		fs.SetOutput(stderr)
	}
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	sessionFlag := fs.String("session-id", "", "harness session id")
	rewakeFlag := fs.Bool("rewake", false, "print delivered message(s) to stderr and exit 2 on first delivery (Claude Code asyncRewake)")
	stopHookFlag := fs.Bool("from-stop-hook", false, "run as Claude Code asyncRewake Stop hook (exits 0 silently in monitor mode)")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote listen [--harness <name>] [--session-id <id>] [--rewake] [--from-stop-hook] [--profile <name>]",
		"Subscribe to SSE wake-up events (plus 30s poll fallback) for pending owner messages and lease/ack them (requires control mode).",
		"  cote listen\n  cote listen --harness claude-code --rewake --from-stop-hook",
	)

	if done, code := parseFlags(fs, args); done {
		if fromStopHook && code != 0 {
			return 0
		}
		return code
	}

	if *stopHookFlag && isEmitDisabled() {
		debuglog.Logf("listen", "skipped: disabled via env or .cote-disable")
		return 0
	}

	hl := ResolveHeadless()
	var profile *config.Profile
	if !hl.Active {
		cfg, err := config.Load()
		if err != nil {
			return listenError(*stopHookFlag, stderr, "load config: %v", err)
		}
		p, err := cfg.Active(*profileFlag)
		if err != nil {
			return listenError(*stopHookFlag, stderr, "%v", err)
		}
		profile = p
	}

	modeCap := config.ModeMonitor
	if hl.Active {
		modeCap = hl.ModeCap
	} else if profile != nil {
		modeCap = profile.ModeCap
	}

	cwd, err := os.Getwd()
	if err != nil {
		return listenError(*stopHookFlag, stderr, "getwd: %v", err)
	}

	var matchedWS string
	var matchedStatus string
	var ruleMode string
	if !hl.Active {
		remote := projectkey.Remote(cwd)
		if ruleList, rErr := rules.LoadDefault(); rErr == nil {
			matchedWS, matchedStatus, ruleMode = rules.ResolveMatch(ruleList, projectkey.ResolveDir(cwd), remote)
		}
	}
	effMode := rules.EffectiveMode(ruleMode, modeCap)

	// CRITICAL monitor-mode guardrail: zero HTTP calls, instant exit 0 in stop hook.
	if effMode != config.ModeControl {
		debuglog.Logf("listen", "skipped: effective mode is %s (profile=%s rule=%s)", effMode, modeCap, ruleMode)
		if *stopHookFlag {
			return 0
		}
		if ruleMode == config.ModeMonitor {
			fmt.Fprintln(stderr, `error: effective mode for this directory is "monitor" (overridden in rules.yaml).`)
		} else {
			fmt.Fprintln(stderr, `error: local mode is "monitor". Run "cote mode set control" to opt in before using cote listen.`)
		}
		return 1
	}

	sessionID := strings.TrimSpace(*sessionFlag)
	if *stopHookFlag && sessionID == "" && stdin != nil {
		rawIn, _ := io.ReadAll(io.LimitReader(stdin, 1<<20))
		var hookIn struct {
			SessionID string `json:"session_id"`
		}
		if len(rawIn) > 0 && json.Unmarshal(rawIn, &hookIn) == nil {
			sessionID = strings.TrimSpace(hookIn.SessionID)
		}
	}

	key, err := projectkey.Key(cwd)
	if err != nil {
		return listenError(*stopHookFlag, stderr, "project key: %v", err)
	}
	if sessionID == "" {
		sessionID = currentSession(key, resolveHarness(profile, *harnessFlag, matchedWS))
	}
	if sessionID == "" {
		return listenError(*stopHookFlag, stderr, "no active session_id found; pass --session-id")
	}

	var client *coteclient.Client
	var leaseFn func() ([]coteclient.LeasedMessage, error)
	var sseToken string

	if hl.Active {
		client = newCoteClient(hl.HubURL, 2*time.Second, effMode)
		sseToken = hl.Token
		leaseFn = func() ([]coteclient.LeasedMessage, error) {
			return leaseAndAckWithToken(client, hl.Token, sessionID, key, profile, stderr)
		}
		debuglog.Logf("listen", "starting headless mode=%s project=%s", effMode, key)
	} else {
		workspace := matchedWS
		if matchedStatus != rules.StatusMatched {
			remote := projectkey.Remote(cwd)
			ruleList, err := rules.LoadDefault()
			if err != nil {
				return listenError(*stopHookFlag, stderr, "load rules: %v", err)
			}
			var ok bool
			workspace, ok = rules.Resolve(ruleList, projectkey.ResolveDir(cwd), remote)
			if !ok {
				return listenError(*stopHookFlag, stderr, "no workspace matched current directory")
			}
		}

		h := resolveHarness(profile, *harnessFlag, workspace)
		node, ok := profile.FindNode(h, workspace)
		if !ok {
			return listenError(*stopHookFlag, stderr, "not enrolled for workspace %q (harness %q)", workspace, h)
		}
		pw, err := secrets.Load(h + "/" + node.NodeID)
		if err != nil {
			return listenError(*stopHookFlag, stderr, "load secret: %v", err)
		}

		client = newCoteClient(profile.HubURL, 2*time.Second, effMode)
		leaseFn = func() ([]coteclient.LeasedMessage, error) {
			return leaseAndAckInbox(client, node, pw, sessionID, key, time.Now(), profile, stderr)
		}
		tok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err != nil {
			return listenError(*stopHookFlag, stderr, "auth node: %v", err)
		}
		sseToken = tok
		debuglog.Logf("listen", "starting workspace=%s harness=%s mode=%s project=%s", workspace, h, effMode, key)
	}

	// Ensure at most one background listener runs per (projectKey, sessionID).
	releasePID := acquireListenPID(key, sessionID)
	defer releasePID()

	// Initial lease check before opening SSE stream.
	if msgs, err := leaseFn(); err == nil && len(msgs) > 0 {
		formatted := formatLeasedMessages(msgs)
		if *rewakeFlag {
			fmt.Fprintln(stderr, formatted)
			return 2
		}
		fmt.Fprintln(stdout, formatted)
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	var wakeMu sync.Mutex
	rewakeTriggered := false
	checkInbox := func() {
		wakeMu.Lock()
		defer wakeMu.Unlock()
		if rewakeTriggered {
			return
		}
		msgs, lErr := leaseFn()
		if lErr != nil || len(msgs) == 0 {
			return
		}
		formatted := formatLeasedMessages(msgs)
		if *rewakeFlag {
			fmt.Fprintln(stderr, formatted)
			rewakeTriggered = true
			cancel()
			return
		}
		fmt.Fprintln(stdout, formatted)
	}

	// Periodic 30s fallback poll in case an SSE wake-up is missed across sleep/reconnect.
	go func() {
		ticker := time.NewTicker(listenPollFallbackInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkInbox()
			}
		}
	}()

	if sseToken != "" {
		err = client.SubscribeMessages(ctx, sseToken, checkInbox)
	} else {
		// Proxy auth mode: rely on the 30s ticker until cancelled.
		<-ctx.Done()
		err = ctx.Err()
	}

	if rewakeTriggered {
		return 2
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		return listenError(*stopHookFlag, stderr, "listen: %v", err)
	}
	return 0
}

func listenError(stopHook bool, stderr io.Writer, format string, args ...any) int {
	if stopHook {
		logEmitError("listen: "+format, args...)
		return 0
	}
	fmt.Fprintf(stderr, "error: "+format+"\n", args...)
	return 1
}

func listenPIDPath(projectKey, sessionID string) string {
	sum := sha256.Sum256([]byte(projectKey + "\x00" + sessionID))
	return filepath.Join(config.StateDir(), "listen-"+hex.EncodeToString(sum[:8])+".pid")
}

func acquireListenPID(projectKey, sessionID string) func() {
	path := listenPIDPath(projectKey, sessionID)
	if data, err := os.ReadFile(path); err == nil {
		if oldPID, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil && oldPID > 0 && oldPID != os.Getpid() {
			if proc, err := os.FindProcess(oldPID); err == nil {
				_ = proc.Signal(syscall.SIGTERM)
			}
		}
	}
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	myPID := strconv.Itoa(os.Getpid()) + "\n"
	_ = os.WriteFile(path, []byte(myPID), 0600)
	_ = os.Chmod(path, 0600)
	return func() {
		if data, err := os.ReadFile(path); err == nil && strings.TrimSpace(string(data)) == strconv.Itoa(os.Getpid()) {
			_ = os.Remove(path)
		}
	}
}
