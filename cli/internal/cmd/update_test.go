package cmd

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"agentcote/cli/internal/antigravity"
	"agentcote/cli/internal/config"
)

func buildTestReleaseArchive(t *testing.T, archiveName, binName string, content []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	if strings.HasSuffix(archiveName, ".zip") {
		zw := zip.NewWriter(&buf)
		fw, err := zw.Create(binName)
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		_, _ = fw.Write(content)
		_ = zw.Close()
		return buf.Bytes()
	}
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	_ = tw.WriteHeader(&tar.Header{
		Name: binName,
		Mode: 0755,
		Size: int64(len(content)),
	})
	_, _ = tw.Write(content)
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestUpdateChecksumVerifiedTamperRejectedAndAutoToggle(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_SKILLS_DIR", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	t.Setenv("COTE_CLAUDE_PLUGINS_FILE", filepath.Join(t.TempDir(), "installed_plugins.json"))

	archiveName, binName := archiveNameForPlatform()
	goodBin := []byte("#!/bin/sh\necho v9.9.9\n")
	goodArchive := buildTestReleaseArchive(t, archiveName, binName, goodBin)
	goodSum := sha256.Sum256(goodArchive)
	goodHash := hex.EncodeToString(goodSum[:])

	tamper := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v9.9.9"}`))
		case "/v9.9.9/SHA256SUMS":
			_, _ = fmt.Fprintf(w, "%s  %s\n", goodHash, archiveName)
		case "/v9.9.9/" + archiveName:
			if tamper {
				_, _ = w.Write([]byte("tampered-payload"))
				return
			}
			_, _ = w.Write(goodArchive)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	targetBin := filepath.Join(t.TempDir(), "cote")
	origContent := []byte("original-binary")
	if err := os.WriteFile(targetBin, origContent, 0755); err != nil {
		t.Fatalf("seed target: %v", err)
	}

	// 1. --check reports update available without touching binary
	var out, errBuf bytes.Buffer
	if code := RunUpdate([]string{"--check", "--release-base", srv.URL, "--target", targetBin}, "1.0.0", &out, &errBuf); code != 0 {
		t.Fatalf("--check failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Update available: 1.0.0 -> v9.9.9") {
		t.Fatalf("unexpected --check output: %q", out.String())
	}

	// 2. Tampered archive is rejected and leaves original binary untouched
	tamper = true
	out.Reset()
	errBuf.Reset()
	if code := RunUpdate([]string{"--release-base", srv.URL, "--target", targetBin, "--yes"}, "1.0.0", &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit on tampered archive")
	}
	if got, _ := os.ReadFile(targetBin); !bytes.Equal(got, origContent) {
		t.Fatalf("tampered update modified target binary!")
	}

	// 3. Valid checksum swaps binary atomically
	tamper = false
	out.Reset()
	errBuf.Reset()
	if code := RunUpdate([]string{"--release-base", srv.URL, "--target", targetBin, "--yes"}, "1.0.0", &out, &errBuf); code != 0 {
		t.Fatalf("valid update failed: code=%d err=%s", code, errBuf.String())
	}
	if got, _ := os.ReadFile(targetBin); !bytes.Equal(got, goodBin) {
		t.Fatalf("expected updated binary content, got %q", string(got))
	}

	// 4. --auto on / status / off
	out.Reset()
	if code := RunUpdate([]string{"--auto", "on"}, "1.0.0", &out, &errBuf); code != 0 {
		t.Fatalf("--auto on failed: %s", errBuf.String())
	}
	out.Reset()
	if code := RunUpdate([]string{"--auto", "status"}, "1.0.0", &out, &errBuf); code != 0 || !strings.Contains(out.String(), "Auto-update: on") {
		t.Fatalf("expected Auto-update: on, got %q", out.String())
	}
	out.Reset()
	if code := RunUpdate([]string{"--auto", "off"}, "1.0.0", &out, &errBuf); code != 0 {
		t.Fatalf("--auto off failed: %s", errBuf.String())
	}
}

func TestUpdateHubVersionForceJSONRefreshHooksAnd404Hint(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_SKILLS_DIR", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	t.Setenv("COTE_CLAUDE_PLUGINS_FILE", filepath.Join(t.TempDir(), "installed_plugins.json"))
	t.Setenv("COTE_UPDATE_URL", "")
	t.Setenv("COTE_RELEASE_BASE", "")

	archiveName, binName := archiveNameForPlatform()
	goodBin := []byte("#!/bin/sh\necho v2.0.0\n")
	goodArchive := buildTestReleaseArchive(t, archiveName, binName, goodBin)
	goodSum := sha256.Sum256(goodArchive)
	goodHash := hex.EncodeToString(goodSum[:])

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/cote/version":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"server_version":"1.0.0","latest_cli_version":"v2.0.0"}`))
		case "/latest.json":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v2.0.0"}`))
		case "/v2.0.0/SHA256SUMS":
			_, _ = fmt.Fprintf(w, "%s  %s\n", goodHash, archiveName)
		case "/v2.0.0/" + archiveName:
			_, _ = w.Write(goodArchive)
		case "/missing/latest.json":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	// Configure profile pointing to our test hub
	cfg := &config.Config{
		Default:    "default",
		AutoUpdate: true,
		Profiles: map[string]config.Profile{
			"default": {HubURL: srv.URL, ModeCap: config.ModeMonitor},
		},
	}
	if err := cfg.Save(); err != nil {
		t.Fatalf("save config: %v", err)
	}

	targetBin := filepath.Join(t.TempDir(), "cote")
	_ = os.WriteFile(targetBin, []byte("old"), 0755)

	// 1. Hub /api/cote/version preferred over GitHub + --check --json
	var out, errBuf bytes.Buffer
	if code := RunUpdate([]string{"--check", "--json", "--target", targetBin}, "v1.0.0", &out, &errBuf); code != 0 {
		t.Fatalf("--check --json failed: code=%d err=%s", code, errBuf.String())
	}
	var res UpdateResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode json: %v (raw=%s)", err, out.String())
	}
	if !res.UpdateAvailable || res.LatestVersion != "v2.0.0" || res.Source != "hub" {
		t.Fatalf("expected hub v2.0.0 update available, got %+v", res)
	}

	// 2. --force reinstalls even when currentVersion == latestVersion
	out.Reset()
	errBuf.Reset()
	if code := RunUpdate([]string{"--force", "--json", "--release-base", srv.URL, "--target", targetBin, "--yes"}, "v2.0.0", &out, &errBuf); code != 0 {
		t.Fatalf("--force failed: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || !res.Updated || !res.Forced {
		t.Fatalf("expected forced update result, got %+v err=%v", res, err)
	}
	if got, _ := os.ReadFile(targetBin); !bytes.Equal(got, goodBin) {
		t.Fatalf("expected forced binary write, got %q", string(got))
	}

	// 3. --refresh-hooks refreshes installed Antigravity hooks without downloading binary
	if err := antigravity.Install(); err != nil {
		t.Fatalf("seed antigravity: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	if code := RunUpdate([]string{"--refresh-hooks", "--json"}, "v2.0.0", &out, &errBuf); code != 0 {
		t.Fatalf("--refresh-hooks failed: code=%d err=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), `"antigravity"`) {
		t.Fatalf("expected antigravity in refreshed_hooks, got %s", out.String())
	}

	// 4. HTTP 404 yields friendly hint mentioning --version, --release-base, GITHUB_TOKEN
	out.Reset()
	errBuf.Reset()
	if code := RunUpdate([]string{"--check", "--release-base", srv.URL + "/missing", "--target", targetBin}, "v1.0.0", &out, &errBuf); code == 0 {
		t.Fatalf("expected non-zero exit on 404")
	}
	if !strings.Contains(errBuf.String(), "--version") || !strings.Contains(errBuf.String(), "GITHUB_TOKEN") {
		t.Fatalf("expected friendly 404 hint, got %q", errBuf.String())
	}
}

func TestIsNewerVersionPrerelease(t *testing.T) {
	for _, c := range []struct {
		cur, latest string
		want        bool
	}{
		{"1.1.0-alpha.1", "1.1.0-beta.1", true},
		{"1.1.0-beta.0", "1.1.0-beta.1", true},
		{"1.1.0-beta.2", "1.1.0-beta.1", false},
		{"1.1.0-beta.1", "1.1.0-beta.1", false},
		{"1.1.0-beta.9", "1.1.0-beta.10", true},
		{"1.1.0-beta.1", "1.1.0", true},
		{"1.1.0", "1.1.0-beta.1", false},
		{"1.0.0", "1.1.0-beta.1", true},
		{"1.1.0-alpha", "1.1.0-999999999999999999999999", false},
		{"1.1.0-1", "1.1.0-999999999999999999999999", true},
	} {
		if got := isNewerVersion(c.cur, c.latest); got != c.want {
			t.Fatalf("isNewerVersion(%s, %s) = %v", c.cur, c.latest, got)
		}
	}
}
