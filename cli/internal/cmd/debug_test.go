package cmd

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"agentcote/cli/internal/debuglog"
)

func TestDebugCommandLifecycleAndDoctorJSON(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	t.Setenv("COTE_SECRETS_BACKEND", "file")
	t.Setenv("COTE_DEBUG", "")
	t.Setenv("COTE_NO_UPDATE_CHECK", "1")

	var out, errBuf bytes.Buffer
	// Initially off
	if code := RunDebug([]string{"status", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("debug status failed: %d %s", code, errBuf.String())
	}
	var st struct {
		Enabled bool   `json:"enabled"`
		LogPath string `json:"log_path"`
	}
	if err := json.Unmarshal(out.Bytes(), &st); err != nil {
		t.Fatalf("decode status json: %v", err)
	}
	if st.Enabled {
		t.Fatalf("expected debug disabled initially")
	}

	// Enable via `cote debug on`
	out.Reset()
	errBuf.Reset()
	if code := RunDebug([]string{"on"}, &out, &errBuf); code != 0 {
		t.Fatalf("debug on failed: %d %s", code, errBuf.String())
	}
	debuglog.Logf("test", "hello Bearer secret_tok_123")

	// Tail
	out.Reset()
	errBuf.Reset()
	if code := RunDebug([]string{"tail", "--lines", "5"}, &out, &errBuf); code != 0 {
		t.Fatalf("debug tail failed: %d %s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "hello Bearer [REDACTED]") || strings.Contains(out.String(), "secret_tok_123") {
		t.Fatalf("unexpected tail output: %q", out.String())
	}

	// Doctor --json includes debug_mode: true
	out.Reset()
	errBuf.Reset()
	_ = RunDoctor([]string{"--json"}, &out, &errBuf)
	var doc DoctorReport
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("decode doctor json: %v (raw=%q)", err, out.String())
	}
	if !doc.DebugMode {
		t.Fatalf("expected doctor debug_mode=true")
	}

	// Clear & off
	out.Reset()
	if code := RunDebug([]string{"clear"}, &out, &errBuf); code != 0 {
		t.Fatalf("debug clear failed: %d %s", code, errBuf.String())
	}
	out.Reset()
	if code := RunDebug([]string{"off"}, &out, &errBuf); code != 0 {
		t.Fatalf("debug off failed: %d %s", code, errBuf.String())
	}
	out.Reset()
	if code := RunDebug([]string{"status", "--json"}, &out, &errBuf); code != 0 {
		t.Fatalf("debug status after off failed: %d", code)
	}
	if err := json.Unmarshal(out.Bytes(), &st); err != nil || st.Enabled {
		t.Fatalf("expected debug disabled after off, got %+v err=%v", st, err)
	}
}
