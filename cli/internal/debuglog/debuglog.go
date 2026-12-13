package debuglog

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"agentcote/cli/internal/config"
)

const (
	maxLogBytes  = 256 * 1024 // 256 KB
	keepLogBytes = 64 * 1024  // ~64 KB
)

var (
	mu sync.Mutex

	reBearer     = regexp.MustCompile(`(?i)(Bearer\s+)[^\s"',;]+`)
	reNodeHeader = regexp.MustCompile(`(?i)(X-Cote-Node-Token\s*[:=]\s*)[^\s"',;]+`)
	reNodeTok    = regexp.MustCompile(`cote_nt_[A-Za-z0-9._-]+`)
	reKVSecret   = regexp.MustCompile(`(?i)(\b(?:password|secret|token)\s*=\s*)[^\s&"',;]+`)
	reJSONSecret = regexp.MustCompile(`(?i)("(?:password|secret|token|api_token|poll_secret)"\s*:\s*")[^"]*(")`)
)

// LogPath returns <StateDir>/debug.log.
func LogPath() string {
	return filepath.Join(config.StateDir(), "debug.log")
}

// Enabled reports whether CLI debug logging is enabled via COTE_DEBUG or config.json.
func Enabled() bool {
	if config.IsDebugEnabled(nil) {
		return true
	}
	cfg, err := config.Load()
	if err != nil {
		return false
	}
	return config.IsDebugEnabled(cfg)
}

// Redact masks bearer tokens, node tokens, and password/secret/token values.
func Redact(s string) string {
	if s == "" {
		return ""
	}
	out := reBearer.ReplaceAllString(s, "${1}[REDACTED]")
	out = reNodeHeader.ReplaceAllString(out, "${1}[REDACTED]")
	out = reNodeTok.ReplaceAllString(out, "cote_nt_[REDACTED]")
	out = reKVSecret.ReplaceAllString(out, "${1}[REDACTED]")
	out = reJSONSecret.ReplaceAllString(out, "${1}[REDACTED]${2}")
	return out
}

// Logf appends a redacted line to <StateDir>/debug.log when debug mode is enabled.
// It is a no-op when disabled, enforces mode 0600, auto-trims at 256 KB keeping
// the last ~64 KB, and swallows all I/O errors.
func Logf(component, format string, args ...any) {
	if !Enabled() {
		return
	}
	msg := Redact(fmt.Sprintf(format, args...))
	msg = strings.ReplaceAll(msg, "\r", " ")
	msg = strings.ReplaceAll(msg, "\n", " ")
	comp := strings.TrimSpace(component)
	if comp == "" {
		comp = "cli"
	}
	line := fmt.Sprintf("%s [%s] %s\n", time.Now().UTC().Format(time.RFC3339), comp, msg)

	mu.Lock()
	defer mu.Unlock()

	path := LogPath()
	trimIfNeeded(path)

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	_, _ = f.WriteString(line)
	_ = f.Chmod(0600)
	_ = f.Close()
}

func trimIfNeeded(path string) {
	info, err := os.Stat(path)
	if err != nil || info.Size() < maxLogBytes {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) < maxLogBytes {
		return
	}
	start := len(data) - keepLogBytes
	if start < 0 {
		start = 0
	}
	// Align to next newline boundary so we don't keep a partial first line.
	if nl := bytes.IndexByte(data[start:], '\n'); nl >= 0 && start+nl+1 < len(data) {
		start += nl + 1
	}
	trimmed := data[start:]
	tmp, err := os.CreateTemp(filepath.Dir(path), "debug-*.tmp")
	if err != nil {
		return
	}
	tmpPath := tmp.Name()
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if _, err := tmp.Write(trimmed); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
		return
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
	}
}

// Tail returns the last n lines of debug.log (default 50 if n <= 0).
func Tail(n int) ([]string, error) {
	if n <= 0 {
		n = 50
	}
	data, err := os.ReadFile(LogPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	raw := strings.TrimRight(string(data), "\r\n")
	if raw == "" {
		return nil, nil
	}
	lines := strings.Split(raw, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}

// Clear removes debug.log if present.
func Clear() error {
	mu.Lock()
	defer mu.Unlock()
	err := os.Remove(LogPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
