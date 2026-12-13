package cmd

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/coteclient"
	"agentcote/cli/internal/harness"
)

const (
	defaultReleaseRepo   = "fivationhq/agentcote"
	updateCheckTTL       = 24 * time.Hour
	updateCheckCacheFile = "update-check.json"
)

type updateCheckCache struct {
	CheckedAt     time.Time `json:"checked_at"`
	LatestVersion string    `json:"latest_version"`
}

// RunUpdate implements `cote update [--check] [--version vX.Y.Z] [--auto on|off|status] [--release-base URL] [--target PATH] [--yes]`.
func RunUpdate(args []string, currentVersion string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("update", flag.ContinueOnError)
	fs.SetOutput(stderr)
	checkOnly := fs.Bool("check", false, "check whether a newer version is available without installing")
	versionFlag := fs.String("version", "", "install a specific release tag (e.g. v1.1.0)")
	autoFlag := fs.String("auto", "", "configure automatic updates on `cote doctor` (on, off, status)")
	releaseBase := fs.String("release-base", "", "override release base URL (for mirrors or testing)")
	targetFlag := fs.String("target", "", "override binary destination path (for testing)")
	_ = fs.Bool("yes", false, "non-interactive confirmation")
	setUsage(fs,
		"cote update [--check] [--version <vX.Y.Z>] [--auto <on|off|status>] [--yes]",
		"Check for or install checksum-verified AgentCote CLI updates and refresh installed harness skills/hooks.",
		"  cote update --check\n  cote update\n  cote update --auto on\n  cote update --version v1.1.0",
	)

	if done, code := parseFlags(fs, args); done {
		return code
	}

	if autoVal := strings.ToLower(strings.TrimSpace(*autoFlag)); autoVal != "" {
		return runUpdateAuto(autoVal, stdout, stderr)
	}

	targetPath := strings.TrimSpace(*targetFlag)
	if targetPath == "" {
		exe, err := os.Executable()
		if err != nil {
			fmt.Fprintf(stderr, "error: locate current executable: %v\n", err)
			return 1
		}
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			exe = resolved
		}
		targetPath = exe
		if !*checkOnly && strings.TrimSpace(*releaseBase) == "" && isHomebrewPath(targetPath) {
			fmt.Fprintln(stdout, "cote is managed by Homebrew. Update with:")
			fmt.Fprintln(stdout, "  brew upgrade fivationhq/tap/cote")
			return 0
		}
	}

	baseURL := strings.TrimRight(strings.TrimSpace(*releaseBase), "/")
	if baseURL == "" {
		baseURL = strings.TrimRight(strings.TrimSpace(os.Getenv("COTE_RELEASE_BASE")), "/")
	}

	wantVersion := strings.TrimSpace(*versionFlag)
	if wantVersion == "" {
		apiURL := strings.TrimSpace(os.Getenv("COTE_UPDATE_URL"))
		if apiURL == "" && baseURL != "" {
			apiURL = baseURL + "/latest.json"
		}
		tag, err := coteclient.LatestReleaseTag(apiURL, 5*time.Second)
		if err != nil {
			fmt.Fprintf(stderr, "error: check latest release: %v\n", err)
			return 1
		}
		wantVersion = tag
		_ = saveUpdateCheckCache(wantVersion)
	}

	newer := isNewerVersion(currentVersion, wantVersion)
	if *checkOnly {
		if newer {
			fmt.Fprintf(stdout, "Update available: %s -> %s (run `cote update`)\n", currentVersion, wantVersion)
		} else {
			fmt.Fprintf(stdout, "cote is up to date (%s).\n", currentVersion)
		}
		return 0
	}

	if !newer && strings.TrimSpace(*versionFlag) == "" {
		fmt.Fprintf(stdout, "cote is already up to date (%s).\n", currentVersion)
		return 0
	}

	if err := downloadAndInstallBinary(wantVersion, baseURL, targetPath); err != nil {
		fmt.Fprintf(stderr, "error: update failed: %v\n", err)
		return 1
	}

	fmt.Fprintf(stdout, "✓ Updated cote to %s (%s)\n", wantVersion, targetPath)
	if refreshed := harness.RefreshInstalled(); len(refreshed) > 0 {
		fmt.Fprintf(stdout, "✓ Refreshed installed harness integrations: %s\n", strings.Join(refreshed, ", "))
	}
	return 0
}

func runUpdateAuto(mode string, stdout, stderr io.Writer) int {
	cfg, err := config.Load()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg = &config.Config{Profiles: map[string]config.Profile{}}
		} else {
			fmt.Fprintf(stderr, "error: load config: %v\n", err)
			return 1
		}
	}
	switch mode {
	case "status":
		state := "off"
		if cfg.AutoUpdate {
			state = "on"
		}
		fmt.Fprintf(stdout, "Auto-update: %s\n", state)
		return 0
	case "on", "true", "1":
		cfg.AutoUpdate = true
		if err := cfg.Save(); err != nil {
			fmt.Fprintf(stderr, "error: save config: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "✓ Auto-update enabled (checked once every 24h during `cote doctor`).")
		return 0
	case "off", "false", "0":
		cfg.AutoUpdate = false
		if err := cfg.Save(); err != nil {
			fmt.Fprintf(stderr, "error: save config: %v\n", err)
			return 1
		}
		fmt.Fprintln(stdout, "✓ Auto-update disabled.")
		return 0
	default:
		fmt.Fprintf(stderr, "error: invalid --auto value %q (expected on, off, or status)\n", mode)
		return 2
	}
}

// CheckForUpdateCached performs at most one release check per 24h (never in hooks)
// and returns the latest tag if newer than currentVersion, or "".
func CheckForUpdateCached(currentVersion, hubURL string) string {
	if strings.TrimSpace(os.Getenv("COTE_NO_UPDATE_CHECK")) == "1" {
		return ""
	}
	if cache, ok := loadUpdateCheckCache(); ok && time.Since(cache.CheckedAt) < updateCheckTTL {
		if isNewerVersion(currentVersion, cache.LatestVersion) {
			return cache.LatestVersion
		}
		return ""
	}
	apiURL := strings.TrimSpace(os.Getenv("COTE_UPDATE_URL"))
	if apiURL == "" && strings.TrimSpace(hubURL) != "" {
		if tag, err := coteclient.LatestReleaseTag(strings.TrimRight(hubURL, "/")+"/api/cote/version", 2*time.Second); err == nil && tag != "" {
			_ = saveUpdateCheckCache(tag)
			if isNewerVersion(currentVersion, tag) {
				return tag
			}
			return ""
		}
	}
	tag, err := coteclient.LatestReleaseTag(apiURL, 2*time.Second)
	if err != nil || tag == "" {
		return ""
	}
	_ = saveUpdateCheckCache(tag)
	if isNewerVersion(currentVersion, tag) {
		return tag
	}
	return ""
}

func isHomebrewPath(p string) bool {
	low := strings.ToLower(p)
	return strings.Contains(low, "/cellar/") ||
		strings.Contains(low, "/caskroom/") ||
		strings.Contains(low, "/homebrew/")
}

func archiveNameForPlatform() (archiveName, binName string) {
	ext := ".tar.gz"
	binName = "cote"
	if runtime.GOOS == "windows" {
		ext = ".zip"
		binName = "cote.exe"
	}
	return fmt.Sprintf("cote_%s_%s%s", runtime.GOOS, runtime.GOARCH, ext), binName
}

func downloadAndInstallBinary(version, releaseBase, targetPath string) error {
	archiveName, binName := archiveNameForPlatform()

	var base string
	if releaseBase != "" {
		base = releaseBase + "/" + version
	} else {
		repo := strings.TrimSpace(os.Getenv("COTE_REPO"))
		if repo == "" {
			repo = defaultReleaseRepo
		}
		base = fmt.Sprintf("https://github.com/%s/releases/download/%s", repo, version)
	}

	sumsBytes, err := coteclient.DownloadBytes(base+"/SHA256SUMS", 1<<20)
	if err != nil {
		return fmt.Errorf("fetch SHA256SUMS: %w", err)
	}
	expectedHash, ok := lookupChecksum(string(sumsBytes), archiveName)
	if !ok {
		return fmt.Errorf("checksum for %s not found in SHA256SUMS", archiveName)
	}

	archiveBytes, err := coteclient.DownloadBytes(base+"/"+archiveName, 64<<20)
	if err != nil {
		return fmt.Errorf("fetch archive %s: %w", archiveName, err)
	}
	sum := sha256.Sum256(archiveBytes)
	actualHash := hex.EncodeToString(sum[:])
	if !strings.EqualFold(actualHash, expectedHash) {
		return fmt.Errorf("checksum mismatch for %s: got %s, want %s", archiveName, actualHash, expectedHash)
	}

	var binBytes []byte
	if strings.HasSuffix(archiveName, ".zip") {
		binBytes, err = extractFromZip(archiveBytes, binName)
	} else {
		binBytes, err = extractFromTarGz(archiveBytes, binName)
	}
	if err != nil {
		return err
	}

	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "cote-update-*.tmp")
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
	if _, err := tmp.Write(binBytes); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func lookupChecksum(sums, filename string) (string, bool) {
	for _, line := range strings.Split(sums, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && (fields[1] == filename || strings.TrimPrefix(fields[1], "*") == filename) {
			return fields[0], true
		}
	}
	return "", false
}

func extractFromTarGz(archive []byte, binName string) ([]byte, error) {
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("gunzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("untar: %w", err)
		}
		if filepath.Base(hdr.Name) == binName && hdr.Typeflag == tar.TypeReg {
			return io.ReadAll(io.LimitReader(tr, 64<<20))
		}
	}
	return nil, fmt.Errorf("binary %q not found in archive", binName)
}

func extractFromZip(archive []byte, binName string) ([]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		return nil, fmt.Errorf("unzip: %w", err)
	}
	for _, f := range zr.File {
		if filepath.Base(f.Name) == binName {
			rc, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer rc.Close()
			return io.ReadAll(io.LimitReader(rc, 64<<20))
		}
	}
	return nil, fmt.Errorf("binary %q not found in zip", binName)
}

func isNewerVersion(current, latest string) bool {
	cParts, cOK := parseSemver(current)
	lParts, lOK := parseSemver(latest)
	if !lOK {
		return false
	}
	if !cOK {
		return strings.TrimPrefix(strings.TrimSpace(current), "v") != strings.TrimPrefix(strings.TrimSpace(latest), "v")
	}
	for i := 0; i < 3; i++ {
		if lParts[i] > cParts[i] {
			return true
		}
		if lParts[i] < cParts[i] {
			return false
		}
	}
	// Same major.minor.patch: consider stable release newer than -dev prerelease.
	return strings.Contains(current, "-") && !strings.Contains(latest, "-")
}

func parseSemver(v string) ([3]int, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i := 0; i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

func loadUpdateCheckCache() (updateCheckCache, bool) {
	var c updateCheckCache
	data, err := os.ReadFile(filepath.Join(config.StateDir(), updateCheckCacheFile))
	if err != nil {
		return c, false
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, false
	}
	return c, true
}

func saveUpdateCheckCache(latest string) error {
	dir := config.StateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.Marshal(updateCheckCache{
		CheckedAt:     time.Now().UTC(),
		LatestVersion: latest,
	})
	if err != nil {
		return err
	}
	path := filepath.Join(dir, updateCheckCacheFile)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}
