package cmd

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAccountFingerprint(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("CODEX_HOME", "")
	writeFile(t, filepath.Join(home, ".claude.json"), `{"oauthAccount":{"accountUuid":"11111111-2222-3333-4444-555555555555","emailAddress":"a@example.com"}}`)
	writeFile(t, filepath.Join(home, ".codex", "auth.json"), `{"tokens":{"account_id":"acct-demo-1","access_token":"x"}}`)

	hex16 := regexp.MustCompile(`^[0-9a-f]{16}$`)
	cc := accountFingerprint("claude-code")
	if !hex16.MatchString(cc) {
		t.Fatalf("claude-code fingerprint %q is not 16 hex", cc)
	}
	if accountFingerprint("Claude-Code") != cc || accountFingerprint("claude") != cc {
		t.Fatal("claude, Claude-Code and claude-code must give the same fingerprint")
	}
	if canonicalHarness(" Claude ") != "claude-code" || canonicalHarness("Codex") != "codex" {
		t.Fatal("canonicalHarness must lowercase and map claude to claude-code")
	}
	cx := accountFingerprint("codex")
	if !hex16.MatchString(cx) || cx == cc {
		t.Fatalf("codex fingerprint %q must be 16 hex and differ from claude-code", cx)
	}
	if accountFingerprint("antigravity") != "" {
		t.Fatal("unknown harness must give no fingerprint")
	}

	// Same id on another machine (other HOME) gives the same fingerprint.
	home2 := t.TempDir()
	t.Setenv("HOME", home2)
	t.Setenv("USERPROFILE", home2)
	writeFile(t, filepath.Join(home2, ".claude.json"), `{"oauthAccount":{"accountUuid":"11111111-2222-3333-4444-555555555555"}}`)
	if accountFingerprint("claude-code") != cc {
		t.Fatal("same account id must give the same fingerprint on every machine")
	}

	// CLAUDE_CONFIG_DIR wins over HOME; a different account gives a different fingerprint.
	cfgDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfgDir)
	writeFile(t, filepath.Join(cfgDir, ".claude.json"), `{"oauthAccount":{"accountUuid":"99999999-2222-3333-4444-555555555555"}}`)
	if got := accountFingerprint("claude-code"); got == cc || !hex16.MatchString(got) {
		t.Fatalf("CLAUDE_CONFIG_DIR account gave %q", got)
	}

	// Missing or malformed files give no fingerprint (per-machine row, as before).
	// Same person in another organization is another subscription.
	writeFile(t, filepath.Join(cfgDir, ".claude.json"), `{"oauthAccount":{"accountUuid":"11111111-2222-3333-4444-555555555555","organizationUuid":"org-demo-2"}}`)
	if got := accountFingerprint("claude-code"); got == cc || !hex16.MatchString(got) {
		t.Fatalf("a different organization must give a different fingerprint, got %q", got)
	}

	// A non-regular file (directory here) is not read.
	if err := os.Remove(filepath.Join(cfgDir, ".claude.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(cfgDir, ".claude.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	if accountFingerprint("claude-code") != "" {
		t.Fatal("a non-regular file must give no fingerprint")
	}

	t.Setenv("CLAUDE_CONFIG_DIR", "")
	empty := t.TempDir()
	t.Setenv("HOME", empty)
	t.Setenv("USERPROFILE", empty)
	if accountFingerprint("claude-code") != "" || accountFingerprint("codex") != "" {
		t.Fatal("missing files must give no fingerprint")
	}
}
