package cmd

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompletionZshBashFish(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))

	required := []string{"debug", "ls", "watch", "owner-login", "steer", "console", "hook-test", "completion", "update"}
	for _, shell := range []string{"zsh", "bash", "fish"} {
		var out, errBuf bytes.Buffer
		if code := RunCompletion([]string{shell}, &out, &errBuf); code != 0 {
			t.Fatalf("completion %s failed: code=%d err=%s", shell, code, errBuf.String())
		}
		script := out.String()
		for _, sub := range required {
			if !strings.Contains(script, sub) {
				t.Fatalf("completion %s missing subcommand %q", shell, sub)
			}
		}
	}

	var out, errBuf bytes.Buffer
	if code := RunCompletion([]string{"powershell"}, &out, &errBuf); code != 2 {
		t.Fatalf("expected exit 2 for unsupported shell, got %d", code)
	}
}
