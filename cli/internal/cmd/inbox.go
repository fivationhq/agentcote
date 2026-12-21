package cmd

import (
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
	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/projectkey"
	"agentcote/cli/internal/rules"
	"agentcote/cli/internal/secrets"
	"agentcote/cli/internal/signing"
)

const (
	inboxHTTPTimeout      = 2 * time.Second
	deliveredMessagesCap  = 500
	deliveredMessagesFile = "delivered-messages.json"
)

// RunInbox implements `cote inbox [--harness H] [--session-id S] [--from-stop-hook] [--profile P] [--json]`.
func RunInbox(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	start := time.Now()

	fromStopHook := false
	for _, a := range args {
		if a == "--from-stop-hook" || a == "-from-stop-hook" {
			fromStopHook = true
			break
		}
	}

	fs := flag.NewFlagSet("inbox", flag.ContinueOnError)
	if fromStopHook {
		fs.SetOutput(io.Discard)
	} else {
		fs.SetOutput(stderr)
	}
	harnessFlag := fs.String("harness", "", "harness name (auto-detected if only one is enrolled)")
	sessionFlag := fs.String("session-id", "", "harness session id")
	stopHookFlag := fs.Bool("from-stop-hook", false, "run as Claude Code Stop hook (monitor-safe, always exits 0)")
	profileFlag := fs.String("profile", "", "profile name")
	jsonOut := fs.Bool("json", false, "output JSON")
	setUsage(fs,
		"cote inbox [--harness <name>] [--session-id <id>] [--from-stop-hook] [--profile <name>] [--json]",
		"Lease, deduplicate, and acknowledge pending owner messages for the current session (requires control mode).",
		"  cote inbox\n  cote inbox --harness claude-code --from-stop-hook",
	)

	if done, code := parseFlags(fs, args); done {
		if fromStopHook && code != 0 {
			return 0
		}
		return code
	}

	isAgyStop := *stopHookFlag && strings.EqualFold(strings.TrimSpace(*harnessFlag), "antigravity")
	emptyStopReturn := func() int {
		if isAgyStop {
			_, _ = io.WriteString(stdout, "{}\n")
		}
		return 0
	}

	if *stopHookFlag && isEmitDisabled() {
		debuglog.Logf("inbox", "skipped: disabled via env or .cote-disable")
		return emptyStopReturn()
	}

	hl := ResolveHeadless()
	var profile *config.Profile
	if !hl.Active {
		cfg, err := config.Load()
		if err != nil {
			if *stopHookFlag {
				logEmitError("inbox load config: %v", err)
				return emptyStopReturn()
			}
			fmt.Fprintf(stderr, "error: load config: %v\n", err)
			return 1
		}
		p, err := cfg.Active(*profileFlag)
		if err != nil {
			if *stopHookFlag {
				logEmitError("inbox active profile: %v", err)
				return emptyStopReturn()
			}
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		profile = p
	}

	modeCap := config.ModeMonitor
	if hl.Active {
		modeCap = hl.ModeCap
	} else if profile != nil {
		modeCap = profile.ModeCap
	}

	sessionID := strings.TrimSpace(*sessionFlag)
	hookCWD := ""
	if *stopHookFlag && sessionID == "" {
		rawIn, _ := io.ReadAll(io.LimitReader(stdin, 1<<20))
		if isAgyStop {
			agyIn := antigravity.ParseInput(rawIn)
			if agyIn.ContinuationActive || strings.EqualFold(strings.TrimSpace(agyIn.TerminationReason), "USER_CANCELED") {
				debuglog.Logf("inbox", "skipped: antigravity continuation=%v reason=%s", agyIn.ContinuationActive, agyIn.TerminationReason)
				return emptyStopReturn()
			}
			sessionID = strings.TrimSpace(agyIn.ConversationID)
			hookCWD = antigravity.EffectiveCWD(agyIn)
		} else {
			var hookIn struct {
				SessionID string `json:"session_id"`
			}
			if len(rawIn) > 0 && json.Unmarshal(rawIn, &hookIn) == nil {
				sessionID = strings.TrimSpace(hookIn.SessionID)
			}
		}
	}

	cwd := hookCWD
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			if isAgyStop {
				logEmitError("inbox: getwd: %v", err)
				return emptyStopReturn()
			}
			return inboxError(*stopHookFlag, stderr, "getwd: %v", err)
		}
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

	// CRITICAL monitor-mode guardrail: zero HTTP calls, zero/empty stdout in stop hook.
	if effMode != config.ModeControl {
		debuglog.Logf("inbox", "skipped: effective mode is %s (profile=%s rule=%s)", effMode, modeCap, ruleMode)
		if *stopHookFlag {
			return emptyStopReturn()
		}
		if ruleMode == config.ModeMonitor {
			fmt.Fprintln(stdout, `Effective mode for this directory is "monitor" (overridden in rules.yaml).`)
		} else {
			fmt.Fprintln(stdout, `Local mode is "monitor" (read-only). Run "cote mode set control" to opt in.`)
		}
		return 0
	}

	key, err := projectkey.Key(cwd)
	if err != nil {
		return inboxError(*stopHookFlag, stderr, "project key: %v", err)
	}
	if sessionID == "" {
		sessionID = currentSession(key, resolveHarness(profile, *harnessFlag, matchedWS))
	}
	if sessionID == "" {
		debuglog.Logf("inbox", "skipped: no active session_id for project=%s", key)
		if *stopHookFlag {
			return emptyStopReturn()
		}
		fmt.Fprintln(stderr, "error: no active session_id found; pass --session-id")
		return 1
	}

	var delivered []coteclient.LeasedMessage
	if hl.Active {
		client := newCoteClient(hl.HubURL, inboxHTTPTimeout, effMode)
		var lerr error
		delivered, lerr = leaseAndAckWithToken(client, hl.Token, sessionID, key, profile, stderr)
		if lerr != nil {
			debuglog.Logf("inbox", "headless lease error: %v", lerr)
			return inboxError(*stopHookFlag, stderr, "headless inbox lease/ack: %v", lerr)
		}
	} else {
		workspace := matchedWS
		if matchedStatus != rules.StatusMatched {
			remote := projectkey.Remote(cwd)
			ruleList, err := rules.LoadDefault()
			if err != nil {
				return inboxError(*stopHookFlag, stderr, "load rules: %v", err)
			}
			var ok bool
			workspace, ok = rules.Resolve(ruleList, projectkey.ResolveDir(cwd), remote)
			if !ok {
				debuglog.Logf("inbox", "skipped: no workspace matched cwd=%s", cwd)
				if *stopHookFlag {
					return emptyStopReturn()
				}
				fmt.Fprintln(stderr, "error: no workspace matched current directory")
				return 1
			}
		}

		h := resolveHarness(profile, *harnessFlag, workspace)
		node, ok := profile.FindNode(h, workspace)
		if !ok {
			return inboxError(*stopHookFlag, stderr, "not enrolled for workspace %q (harness %q)", workspace, h)
		}

		pw, err := secrets.Load(h + "/" + node.NodeID)
		if err != nil {
			return inboxError(*stopHookFlag, stderr, "load secret: %v", err)
		}

		client := newCoteClient(profile.HubURL, inboxHTTPTimeout, effMode)
		var lerr error
		delivered, lerr = leaseAndAckInbox(client, node, pw, sessionID, key, start, profile, stderr)
		if lerr != nil {
			debuglog.Logf("inbox", "lease error workspace=%s harness=%s err=%v", workspace, h, lerr)
			return inboxError(*stopHookFlag, stderr, "inbox lease/ack: %v", lerr)
		}
		debuglog.Logf("inbox", "ok workspace=%s harness=%s mode=%s delivered=%d", workspace, h, effMode, len(delivered))
	}

	if *stopHookFlag {
		if len(delivered) == 0 {
			return emptyStopReturn()
		}
		formatted := formatLeasedMessages(delivered)
		decision := "block"
		if isAgyStop {
			decision = "continue"
		}
		payload := struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}{
			Decision: decision,
			Reason:   formatted,
		}
		enc, err := json.Marshal(payload)
		if err != nil {
			logEmitError("marshal stop hook output: %v", err)
			return emptyStopReturn()
		}
		_, _ = stdout.Write(enc)
		_, _ = io.WriteString(stdout, "\n")
		return 0
	}

	if *jsonOut {
		if delivered == nil {
			delivered = []coteclient.LeasedMessage{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(delivered)
		return 0
	}

	if len(delivered) == 0 {
		fmt.Fprintln(stdout, "No pending messages.")
	} else {
		fmt.Fprintln(stdout, formatLeasedMessages(delivered))
	}
	if !hl.Active && profile != nil && profile.CollabCap != "" && profile.CollabCap != config.CollabOff {
		if ctx, code, _ := resolveCollabSessionContext(*profileFlag, *harnessFlag, sessionID); code == 0 {
			printCollabUnreadHint(stdout, ctx.Client, ctx.Token, ctx.ProjectKey, ctx.SessionID, ctx.CollabCap, !profile.HubWorkInline)
		}
	}
	return 0
}

func inboxError(stopHook bool, stderr io.Writer, format string, args ...any) int {
	if stopHook {
		logEmitError("inbox: "+format, args...)
		return 0
	}
	fmt.Fprintf(stderr, "error: "+format+"\n", args...)
	return 1
}

func leaseAndAckWithToken(
	client *coteclient.Client,
	tok, sessionID, projectKey string,
	profile *config.Profile,
	stderr io.Writer,
) ([]coteclient.LeasedMessage, error) {
	res, err := client.Lease(tok, sessionID, projectKey, 5)
	if err != nil {
		return nil, err
	}
	if res == nil || len(res.Messages) == 0 {
		return nil, nil
	}
	fresh, ackIDs := verifyAndRecordLeased(res, profile, stderr)
	if res.LeaseGen != "" && len(ackIDs) > 0 {
		if err := client.Ack(tok, ackIDs, res.LeaseGen); err != nil {
			logEmitError("inbox ack failed: %v", err)
		}
	}
	return fresh, nil
}

func leaseAndAckInbox(
	client *coteclient.Client,
	node config.NodeRef,
	pw, sessionID, projectKey string,
	start time.Time,
	profile *config.Profile,
	stderr io.Writer,
) ([]coteclient.LeasedMessage, error) {
	tok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw)
	if err != nil {
		return nil, err
	}

	res, err := client.Lease(tok, sessionID, projectKey, 5)
	if errors.Is(err, coteclient.ErrUnauthorized) && time.Since(start) < 1500*time.Millisecond {
		client.InvalidateToken(node.NodeID)
		tok, err = client.AuthNodeFor(node.NodeID, node.Identity, pw)
		if err == nil {
			res, err = client.Lease(tok, sessionID, projectKey, 5)
		}
	}
	if err != nil {
		return nil, err
	}
	if res == nil || len(res.Messages) == 0 {
		return nil, nil
	}

	fresh, ackIDs := verifyAndRecordLeased(res, profile, stderr)
	if res.LeaseGen != "" && len(ackIDs) > 0 {
		if err := client.Ack(tok, ackIDs, res.LeaseGen); err != nil {
			logEmitError("inbox ack failed: %v", err)
		}
	}
	return fresh, nil
}

type deliveredState struct {
	IDs    []string `json:"ids"`
	Nonces []string `json:"nonces,omitempty"`
}

func verifyAndRecordLeased(res *coteclient.LeaseResult, profile *config.Profile, stderr io.Writer) ([]coteclient.LeasedMessage, []string) {
	state := loadDeliveredState()
	seenIDs := make(map[string]struct{}, len(state.IDs))
	for _, id := range state.IDs {
		seenIDs[id] = struct{}{}
	}
	seenNonces := make(map[string]struct{}, len(state.Nonces))
	for _, n := range state.Nonces {
		seenNonces[n] = struct{}{}
	}

	requireSigned := profile != nil && profile.RequireSignedControl
	pinnedPub := ""
	pinnedKeyID := ""
	if profile != nil {
		pinnedPub = strings.TrimSpace(profile.OwnerPubKey)
		pinnedKeyID = strings.TrimSpace(profile.OwnerKeyID)
	}

	var fresh []coteclient.LeasedMessage
	ackIDs := make([]string, 0, len(res.Messages))
	now := time.Now().UTC()

	for _, m := range res.Messages {
		if _, dup := seenIDs[m.ID]; dup {
			ackIDs = append(ackIDs, m.ID)
			continue
		}

		hasSig := strings.TrimSpace(m.SigVersion) != "" || strings.TrimSpace(m.Signature) != ""
		if requireSigned {
			if pinnedPub == "" {
				msg := fmt.Sprintf("SECURITY: refused message %s — require_signed_control is enabled but no owner key is pinned (run 'cote trust')", m.ID)
				debuglog.Logf("inbox", "%s", msg)
				if stderr != nil {
					fmt.Fprintln(stderr, msg)
				}
				continue
			}
			if !hasSig {
				msg := fmt.Sprintf("SECURITY: refused unsigned message %s (require_signed_control=true)", m.ID)
				debuglog.Logf("inbox", "%s", msg)
				if stderr != nil {
					fmt.Fprintln(stderr, msg)
				}
				continue
			}
		}

		if hasSig && pinnedPub != "" {
			if _, replayed := seenNonces[m.SigNonce]; m.SigNonce != "" && replayed {
				msg := fmt.Sprintf("SECURITY: refused replayed signed message %s (duplicate nonce)", m.ID)
				debuglog.Logf("inbox", "%s", msg)
				if stderr != nil {
					fmt.Fprintln(stderr, msg)
				}
				continue
			}
			env := signing.Envelope{
				SessionID:  res.SessionID,
				Kind:       m.Kind,
				Body:       m.Body,
				Choice:     m.Choice,
				SigVersion: m.SigVersion,
				SigKeyID:   m.SigKeyID,
				SigNonce:   m.SigNonce,
				SigAt:      m.SigAt,
				SigExpires: m.SigExpires,
				Signature:  m.Signature,
			}
			if err := signing.VerifyControl(pinnedPub, pinnedKeyID, env, now); err != nil {
				msg := fmt.Sprintf("SECURITY: refused message %s — signature verification failed: %v", m.ID, err)
				debuglog.Logf("inbox", "%s", msg)
				if stderr != nil {
					fmt.Fprintln(stderr, msg)
				}
				continue
			}
		}

		seenIDs[m.ID] = struct{}{}
		state.IDs = append(state.IDs, m.ID)
		if m.SigNonce != "" {
			seenNonces[m.SigNonce] = struct{}{}
			state.Nonces = append(state.Nonces, m.SigNonce)
		}
		ackIDs = append(ackIDs, m.ID)
		fresh = append(fresh, m)
	}

	if len(fresh) > 0 {
		_ = saveDeliveredState(state)
	}
	return fresh, ackIDs
}

func formatLeasedMessages(msgs []coteclient.LeasedMessage) string {
	parts := make([]string, 0, len(msgs))
	for _, m := range msgs {
		var header string
		switch m.Kind {
		case "answer":
			header = "[AgentCote — Owner answer]"
		case "stop":
			header = "[AgentCote — Owner requested wrap-up]"
		default:
			header = "[AgentCote — Owner instruction]"
		}
		var lines []string
		lines = append(lines, header)
		if q := strings.Join(strings.Fields(SanitizePeerText(m.Question)), " "); q != "" && m.Kind == "answer" {
			lines = append(lines, fmt.Sprintf("Your earlier question was: \"%s\"", q))
		}
		if strings.TrimSpace(m.Choice) != "" {
			lines = append(lines, "Choice: "+strings.TrimSpace(m.Choice))
		}
		if strings.TrimSpace(m.Body) != "" {
			lines = append(lines, strings.TrimSpace(m.Body))
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n\n")
}

func deliveredFilePath() string {
	return filepath.Join(config.StateDir(), deliveredMessagesFile)
}

func loadDeliveredState() deliveredState {
	data, err := os.ReadFile(deliveredFilePath())
	if err != nil {
		return deliveredState{}
	}
	var st deliveredState
	if err := json.Unmarshal(data, &st); err == nil && (st.IDs != nil || st.Nonces != nil) {
		return st
	}
	// Backwards-compatible fallback for legacy []string array format.
	var legacyIDs []string
	if err := json.Unmarshal(data, &legacyIDs); err == nil {
		return deliveredState{IDs: legacyIDs}
	}
	return deliveredState{}
}

func saveDeliveredState(st deliveredState) error {
	if len(st.IDs) > deliveredMessagesCap {
		st.IDs = st.IDs[len(st.IDs)-deliveredMessagesCap:]
	}
	if len(st.Nonces) > deliveredMessagesCap {
		st.Nonces = st.Nonces[len(st.Nonces)-deliveredMessagesCap:]
	}
	dir := config.StateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "delivered-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, deliveredFilePath()); err != nil {
		return err
	}
	cleanup = false
	return nil
}
