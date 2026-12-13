package debuglog

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedactMasksAllSecretPatterns(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))

	fakeJWT := "eyJhbGciOi" + "JIUzI1NiJ9.payload.sig"
	fakeNodeTok := "cote_nt_" + "testnode0000"
	in := `Authorization: Bearer ` + fakeJWT + ` X-Cote-Node-Token: ` + fakeNodeTok + ` password=hunter2 secret=mysec token=tok999 {"password":"p1","token":"t1"}`
	got := Redact(in)

	for _, leaked := range []string{"JIUzI1NiJ9", "testnode0000", "hunter2", "mysec", "tok999", "p1", "t1"} {
		if strings.Contains(got, leaked) {
			t.Fatalf("Redact leaked %q in %q", leaked, got)
		}
	}
	if !strings.Contains(got, "[REDACTED]") {
		t.Fatalf("expected [REDACTED] marker in %q", got)
	}
}

func TestLogfDisabledEnabledPermissionsTrimAndClear(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	t.Setenv("COTE_DEBUG", "")

	// Disabled: no-op
	Logf("test", "should not write")
	if _, err := os.Stat(LogPath()); !os.IsNotExist(err) {
		t.Fatalf("expected no debug.log when disabled, err=%v", err)
	}

	// Enabled via env: writes redacted line with mode 0600
	t.Setenv("COTE_DEBUG", "1")
	Logf("emit", "sending Bearer supersecret123 password=pw1")

	info, err := os.Stat(LogPath())
	if err != nil {
		t.Fatalf("stat debug.log: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected mode 0600, got %o", perm)
	}

	lines, err := Tail(10)
	if err != nil || len(lines) != 1 {
		t.Fatalf("expected 1 line, got %d err=%v", len(lines), err)
	}
	if strings.Contains(lines[0], "supersecret123") || strings.Contains(lines[0], "pw1") {
		t.Fatalf("secret leaked in debug.log: %s", lines[0])
	}

	// Auto-trim at 256 KB keeping last ~64 KB
	bigChunk := strings.Repeat("x", 1024) + "\n"
	f, err := os.OpenFile(LogPath(), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatalf("open log: %v", err)
	}
	for i := 0; i < 270; i++ {
		_, _ = f.WriteString(bigChunk)
	}
	_ = f.Close()

	Logf("emit", "after-trim-marker")
	info, err = os.Stat(LogPath())
	if err != nil {
		t.Fatalf("stat after trim: %v", err)
	}
	if info.Size() >= maxLogBytes {
		t.Fatalf("expected log to be trimmed below %d bytes, got %d", maxLogBytes, info.Size())
	}
	tail, err := Tail(1)
	if err != nil || len(tail) != 1 || !strings.Contains(tail[0], "after-trim-marker") {
		t.Fatalf("expected after-trim-marker at tail, got %v err=%v", tail, err)
	}

	if err := Clear(); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if _, err := os.Stat(LogPath()); !os.IsNotExist(err) {
		t.Fatalf("expected debug.log removed after Clear()")
	}
}
