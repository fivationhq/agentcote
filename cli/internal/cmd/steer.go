package cmd

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/debuglog"
	"agentcote/cli/internal/secrets"
	"agentcote/cli/internal/signing"
)

func ownerSecretKey(profileName string) string {
	name := strings.TrimSpace(profileName)
	if name == "" {
		name = "default"
	}
	return "owner:" + name
}

// RunOwnerLogin implements `cote owner-login --code <XXXX-XXXX> [--url <hub-url>] [--profile <name>]`.
func RunOwnerLogin(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("owner-login", flag.ContinueOnError)
	fs.SetOutput(stderr)
	codeFlag := fs.String("code", "", "8-character single-use pairing code from the AgentCote dashboard")
	urlFlag := fs.String("url", "", "AgentCote hub URL (defaults to active profile)")
	clearFlag := fs.Bool("clear", false, "remove the saved owner login and signing key from this computer")
	profileFlag := fs.String("profile", "", "profile name")
	setUsage(fs,
		"cote owner-login (--code <XXXX-XXXX> | --clear) [--url <hub-url>] [--profile <name>]",
		"Redeem a single-use PC pairing code from the AgentCote dashboard and save an owner token in the local keyring. Programs you run on this computer can read it; `cote console` doesn't save one.",
		"  cote owner-login --code ABCD-EFGH\n  cote owner-login --clear\n  cote owner-login --url https://cote.example.com --code ABCD-EFGH",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	if *clearFlag {
		return clearOwnerCredentials(*profileFlag, stdout, stderr)
	}

	pairingCode := strings.TrimSpace(*codeFlag)
	if pairingCode == "" {
		fmt.Fprintln(stderr, "error: --code is required (generate one on the AgentCote dashboard under Sign in another device)")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}

	profileName := resolveProfileName(cfg, *profileFlag)
	hubURL := strings.TrimRight(strings.TrimSpace(*urlFlag), "/")
	if hubURL == "" {
		if p, err := cfg.Active(*profileFlag); err == nil && p != nil {
			hubURL = strings.TrimRight(strings.TrimSpace(p.HubURL), "/")
		}
	}
	if hubURL == "" {
		fmt.Fprintln(stderr, "error: no hub URL configured; pass --url https://cote.example.com or run `cote login --url <url>` first")
		return 2
	}

	mode := config.ModeMonitor
	if p, err := cfg.Active(*profileFlag); err == nil && p != nil {
		mode = p.ModeCap
	}

	client := newCoteClient(hubURL, 10*time.Second, mode)
	token, email, err := client.RedeemQRCode(pairingCode)
	if err != nil {
		debuglog.Logf("owner-login", "redeem failed hub=%s err=%v", hubURL, err)
		fmt.Fprintf(stderr, "error: owner login failed: %v\n", err)
		return 1
	}

	// Ensure profile exists with hubURL if --url was passed and profile wasn't saved yet.
	if _, exists := cfg.Profiles[profileName]; !exists {
		if cfg.Profiles == nil {
			cfg.Profiles = map[string]config.Profile{}
		}
		cfg.Profiles[profileName] = config.Profile{
			HubURL:  hubURL,
			ModeCap: config.ModeMonitor,
			Nodes:   map[string]config.NodeRef{},
		}
		if cfg.Default == "" {
			cfg.Default = profileName
		}
		_ = cfg.Save()
	}

	if err := secrets.Store(ownerSecretKey(profileName), token); err != nil {
		fmt.Fprintf(stderr, "error: store owner token: %v\n", err)
		return 1
	}

	debuglog.Logf("owner-login", "ok profile=%s hub=%s", profileName, hubURL)
	if email != "" {
		fmt.Fprintf(stdout, "✓ Signed in as owner (%s) for profile %q.\n", email, profileName)
	} else {
		fmt.Fprintf(stdout, "✓ Owner token saved for profile %q.\n", profileName)
	}
	fmt.Fprintln(stdout, "You can now run `cote ls` across all workspaces and `cote steer --session <id> --text \"...\"`.")
	fmt.Fprintln(stdout, savedCredentialNote)
	return 0
}

const savedCredentialNote = "Note: programs you run on this computer, including agents, can read this and act as you. " +
	"`cote console` doesn't save it. Remove it with `cote owner-login --clear`."

// clearOwnerCredentials removes what lets this computer act as the owner. The
// pinned key and the rule that messages must be signed stay as they are.
func clearOwnerCredentials(profileFlag string, stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}
	name := resolveProfileName(cfg, profileFlag)
	code := 0
	for _, c := range []struct{ what, id string }{
		{"owner login", ownerSecretKey(name)},
		{"signing key", signingSeedKeyPrefix + name},
	} {
		if err := secrets.Delete(c.id); err != nil {
			fmt.Fprintf(stderr, "error: the saved %s was not removed: %v\n", c.what, err)
			code = 1
		}
	}
	if code == 0 {
		fmt.Fprintf(stdout, "✓ Removed the saved owner login and signing key for profile %q.\n", name)
	}
	return code
}

// RunSteer implements `cote steer --session <id> --text "..." [--kind instruction|answer] [--profile <name>] [--json]`.
func RunSteer(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("steer", flag.ContinueOnError)
	fs.SetOutput(stderr)
	sessionFlag := fs.String("session", "", "target session ID (from `cote ls`)")
	textFlag := fs.String("text", "", "instruction or answer text to send")
	kindFlag := fs.String("kind", "instruction", "message kind: instruction, answer, or stop")
	profileFlag := fs.String("profile", "", "profile name")
	jsonOut := fs.Bool("json", false, "output machine-readable JSON")
	setUsage(fs,
		"cote steer --session <id> --text \"...\" [--kind instruction|answer] [--profile <name>] [--json]",
		"Send an owner-only instruction or answer to an active session (requires `cote owner-login`).",
		"  cote steer --session sess_123 --text \"Focus on the unit tests next\"\n  cote steer --session sess_123 --kind answer --text \"Use PostgreSQL\"",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	sessionID := strings.TrimSpace(*sessionFlag)
	text := strings.TrimSpace(*textFlag)
	rawKind := strings.ToLower(strings.TrimSpace(*kindFlag))
	var apiKind string
	switch rawKind {
	case "", "instruction", "instruct":
		apiKind = "instruct"
	case "answer":
		apiKind = "answer"
	case "stop":
		apiKind = "stop"
	default:
		fmt.Fprintf(stderr, "error: invalid --kind %q (expected instruction, answer, or stop)\n", *kindFlag)
		return 2
	}

	if sessionID == "" {
		fmt.Fprintln(stderr, "error: --session is required (run `cote ls` to see active session IDs)")
		return 2
	}
	if apiKind != "stop" && text == "" {
		fmt.Fprintln(stderr, "error: --text is required")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}
	profileName := resolveProfileName(cfg, *profileFlag)
	profile, err := cfg.Active(*profileFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	ownerTok, err := secrets.Load(ownerSecretKey(profileName))
	if err != nil || strings.TrimSpace(ownerTok) == "" {
		fmt.Fprintf(stderr, "error: not signed in as owner for profile %q.\n", profileName)
		fmt.Fprintln(stderr, "Sign in with a single-use pairing code from the AgentCote dashboard:")
		fmt.Fprintln(stderr, "  cote owner-login --code <XXXX-XXXX>")
		return 1
	}

	client := newCoteClient(profile.HubURL, 5*time.Second, profile.ModeCap)
	env := signing.Envelope{
		SessionID: sessionID,
		Kind:      apiKind,
		Body:      text,
	}
	signed := false
	if seedB64, err := secrets.Load(signingSeedKeyPrefix + profileName); err == nil && strings.TrimSpace(seedB64) != "" {
		if priv, err := signing.DecodeSeed(seedB64); err == nil {
			if signedEnv, err := signing.SignControl(priv, sessionID, apiKind, text, "", time.Now().UTC(), signing.DefaultTTL); err == nil {
				env = signedEnv
				signed = true
			}
		}
	}
	msgID, err := client.SendSignedMessage(strings.TrimSpace(ownerTok), env)
	if err != nil {
		debuglog.Logf("steer", "send failed session=%s kind=%s err=%v", sessionID, apiKind, err)
		if errors.Is(err, coteclient.ErrUnauthorized) {
			fmt.Fprintln(stderr, "error: owner token expired or unauthorized. Re-authenticate with:")
			fmt.Fprintln(stderr, "  cote owner-login --code <XXXX-XXXX>")
			return 1
		}
		fmt.Fprintf(stderr, "error: send message: %v\n", err)
		return 1
	}

	debuglog.Logf("steer", "ok session=%s kind=%s message_id=%s", sessionID, apiKind, msgID)
	if *jsonOut {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(map[string]any{
			"ok":         true,
			"session_id": sessionID,
			"kind":       apiKind,
			"message_id": msgID,
			"signed":     signed,
		})
		return 0
	}
	sigNote := ""
	if signed {
		sigNote = " [signed]"
	}
	if msgID != "" {
		fmt.Fprintf(stdout, "✓ Queued %s for session %s (message %s)%s.\n", apiKind, sessionID, msgID, sigNote)
	} else {
		fmt.Fprintf(stdout, "✓ Queued %s for session %s%s.\n", apiKind, sessionID, sigNote)
	}
	return 0
}
