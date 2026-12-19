package cmd

import (
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/secrets"
	"agentcote/cli/internal/signing"
)

const signingSeedKeyPrefix = "signing-seed:"

// RunTrust implements `cote trust [--require-signed | --allow-unsigned] [--unlock-passphrase] [--passphrase-env ENV] [--clear] [--profile P] [--json]`.
func RunTrust(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("trust", flag.ContinueOnError)
	fs.SetOutput(stderr)
	requireSigned := fs.Bool("require-signed", false, "require valid Ed25519 signatures on all control messages")
	allowUnsigned := fs.Bool("allow-unsigned", false, "allow unsigned control messages while keeping key pinned")
	unlockPass := fs.Bool("unlock-passphrase", false, "decrypt and store the owner signing key locally for `cote steer` (reads passphrase from stdin or --passphrase-env)")
	passEnv := fs.String("passphrase-env", "", "environment variable containing the signing backup passphrase")
	clearFlag := fs.Bool("clear", false, "remove pinned owner signing key and disable strict signing")
	profileFlag := fs.String("profile", "", "profile name")
	jsonOut := fs.Bool("json", false, "output JSON")
	setUsage(fs,
		"cote trust [--require-signed | --allow-unsigned] [--unlock-passphrase] [--clear] [--profile <name>] [--json]",
		"Pin the owner's Ed25519 control signing public key from the hub and configure local signature enforcement.",
		"  cote trust\n  cote trust --require-signed\n  cote trust --allow-unsigned\n  cote trust --clear",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}
	if *requireSigned && *allowUnsigned {
		fmt.Fprintln(stderr, "error: cannot combine --require-signed and --allow-unsigned")
		return 2
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintf(stderr, "error: load config: %v\n", err)
		return 1
	}
	pName := resolveProfileName(cfg, *profileFlag)
	profile, err := cfg.Active(*profileFlag)
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}

	if *clearFlag {
		profile.OwnerPubKey = ""
		profile.OwnerKeyID = ""
		profile.RequireSignedControl = false
		cfg.Profiles[pName] = *profile
		if err := cfg.Save(); err != nil {
			fmt.Fprintf(stderr, "error: save config: %v\n", err)
			return 1
		}
		_ = secrets.Delete(signingSeedKeyPrefix + pName)
		syncProfileTelemetry(profile)
		pushMachinePolicy(pName, stderr)
		if *jsonOut {
			_ = json.NewEncoder(stdout).Encode(map[string]any{
				"ok":                     true,
				"cleared":                true,
				"require_signed_control": false,
			})
			return 0
		}
		fmt.Fprintf(stdout, "Cleared pinned owner signing key (profile %q).\n", pName)
		return 0
	}

	client := newCoteClient(profile.HubURL, 5*time.Second, profile.ModeCap)
	var tok string
	if ownerTok, err := secrets.Load("owner:" + pName); err == nil && strings.TrimSpace(ownerTok) != "" {
		tok = strings.TrimSpace(ownerTok)
	}
	if tok == "" && !*unlockPass {
		// Fall back to any enrolled node's token for GET /api/cote/signing-key.
		for k, node := range profile.Nodes {
			parts := strings.SplitN(k, "/", 2)
			if len(parts) == 0 {
				continue
			}
			h := parts[0]
			pw, err := secrets.Load(h + "/" + node.NodeID)
			if err != nil || strings.TrimSpace(pw) == "" {
				continue
			}
			if nodeTok, err := client.AuthNodeFor(node.NodeID, node.Identity, pw); err == nil && nodeTok != "" {
				tok = nodeTok
				break
			}
		}
	}
	if tok == "" {
		if *unlockPass {
			fmt.Fprintln(stderr, "error: owner login required to unlock encrypted backup; run `cote owner-login --code <XXXX-XXXX>` first")
		} else {
			fmt.Fprintln(stderr, "error: no enrolled node or owner login found; run `cote enroll` or `cote owner-login` first")
		}
		return 1
	}

	info, err := client.GetSigningKey(tok)
	if err != nil {
		fmt.Fprintf(stderr, "error: fetch signing key from hub: %v\n", err)
		return 1
	}
	if !info.Enabled || strings.TrimSpace(info.PublicKey) == "" {
		fmt.Fprintln(stderr, "error: control signing is not enabled on this hub yet (enable it in Account -> Signed Control Messages)")
		return 1
	}

	pub, err := signing.DecodePublicKey(info.PublicKey)
	if err != nil {
		fmt.Fprintf(stderr, "error: hub returned invalid public key: %v\n", err)
		return 1
	}
	computedID := signing.KeyID(pub)
	if info.KeyID != "" && !strings.EqualFold(info.KeyID, computedID) {
		fmt.Fprintf(stderr, "error: hub key_id %q does not match public key fingerprint %s\n", info.KeyID, computedID)
		return 1
	}

	profile.OwnerPubKey = strings.TrimSpace(info.PublicKey)
	profile.OwnerKeyID = computedID
	if *requireSigned {
		profile.RequireSignedControl = true
	} else if *allowUnsigned {
		profile.RequireSignedControl = false
	}
	cfg.Profiles[pName] = *profile
	if err := cfg.Save(); err != nil {
		fmt.Fprintf(stderr, "error: save config: %v\n", err)
		return 1
	}
	syncProfileTelemetry(profile)
	pushMachinePolicy(pName, stderr)

	unlocked := false
	if *unlockPass {
		if strings.TrimSpace(info.EncryptedBackup) == "" {
			fmt.Fprintln(stderr, "error: no encrypted backup is stored on the hub (or owner token missing; run `cote owner-login` first)")
			return 1
		}
		pass := ""
		if envName := strings.TrimSpace(*passEnv); envName != "" {
			pass = os.Getenv(envName)
		} else if stdin != nil {
			raw, _ := io.ReadAll(io.LimitReader(stdin, 4096))
			pass = strings.TrimRight(string(raw), "\r\n")
		}
		if pass == "" {
			fmt.Fprintln(stderr, "error: passphrase required on stdin or via --passphrase-env")
			return 2
		}
		priv, err := signing.DecryptBackup(info.EncryptedBackup, pass)
		if err != nil {
			fmt.Fprintf(stderr, "error: unlock signing key: %v\n", err)
			return 1
		}
		seedB64 := base64.RawURLEncoding.EncodeToString(priv.Seed())
		if err := secrets.Store(signingSeedKeyPrefix+pName, seedB64); err != nil {
			fmt.Fprintf(stderr, "error: save unlocked signing seed: %v\n", err)
			return 1
		}
		unlocked = true
	}

	formatted := signing.FormatKeyID(computedID)
	if *jsonOut {
		_ = json.NewEncoder(stdout).Encode(map[string]any{
			"ok":                     true,
			"key_id":                 computedID,
			"fingerprint":            formatted,
			"require_signed_control": profile.RequireSignedControl,
			"signing_policy":         profile.SigningPolicy(),
			"unlocked_for_steer":     unlocked,
		})
		return 0
	}

	fmt.Fprintf(stdout, "✓ Pinned owner control signing key: %s (profile %q)\n", formatted, pName)
	if profile.RequireSignedControl {
		fmt.Fprintln(stdout, "  Enforcement: REQUIRED (unsigned or tampered control messages will be rejected locally)")
	} else {
		fmt.Fprintln(stdout, "  Enforcement: optional (run `cote trust --require-signed` or `cote mode set control --require-signed` to reject unsigned messages)")
	}
	if unlocked {
		fmt.Fprintln(stdout, "  Local signing seed unlocked in keychain (`cote steer` will sign messages automatically).")
		fmt.Fprintln(stdout, "  "+savedCredentialNote)
	}
	return 0
}

// tryAutoPinSigningKey fetches the hub's signing key after enrollment and pins it if enabled.
func tryAutoPinSigningKey(cfg *config.Config, pName string, profile *config.Profile, client *coteclient.Client, nodeTok string, stdout io.Writer) {
	if cfg == nil || profile == nil || client == nil || nodeTok == "" {
		return
	}
	info, err := client.GetSigningKey(nodeTok)
	if err != nil || !info.Enabled || strings.TrimSpace(info.PublicKey) == "" {
		return
	}
	pub, err := signing.DecodePublicKey(info.PublicKey)
	if err != nil {
		return
	}
	kid := signing.KeyID(pub)
	profile.OwnerPubKey = strings.TrimSpace(info.PublicKey)
	profile.OwnerKeyID = kid
	cfg.Profiles[pName] = *profile
	if err := cfg.Save(); err == nil && stdout != nil {
		fmt.Fprintf(stdout, "✓ Pinned owner control signing key: %s (enforce with `cote mode set control --require-signed`)\n", signing.FormatKeyID(kid))
	}
}

// syncProfileTelemetry pushes the profile's updated X-Cote-Mode and X-Cote-Signed
// headers to the hub for all enrolled nodes (best-effort, 2s timeout, never fails).
func syncProfileTelemetry(profile *config.Profile) {
	if profile == nil || strings.TrimSpace(profile.HubURL) == "" || len(profile.Nodes) == 0 {
		return
	}
	client := coteclient.New(profile.HubURL, 2*time.Second).
		WithTelemetry(profile.ModeCap, CLIVersion).
		WithSigningPolicy(profile.SigningPolicy())

	var wg sync.WaitGroup
	for k, node := range profile.Nodes {
		parts := strings.SplitN(k, "/", 2)
		if len(parts) == 0 || parts[0] == "" {
			continue
		}
		h := parts[0]
		n := node
		wg.Add(1)
		go func() {
			defer wg.Done()
			pw, err := secrets.Load(h + "/" + n.NodeID)
			if err != nil || strings.TrimSpace(pw) == "" {
				return
			}
			tok, err := client.AuthNodeFor(n.NodeID, n.Identity, pw)
			if err != nil || tok == "" {
				return
			}
			_, _, _ = client.Me(tok)
		}()
	}
	wg.Wait()
}
