package coteclient

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultReleaseRepo   = "fivationhq/agentcote"
	updateDownloadTimout = 30 * time.Second
)

// LatestReleaseTag fetches the latest release tag (e.g. "v1.1.0") from either a
// GitHub releases API endpoint or an AgentCote hub /api/cote/version endpoint.
func LatestReleaseTag(apiURL string, timeout time.Duration) (string, error) {
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	u := strings.TrimSpace(apiURL)
	if u == "" {
		u = "https://api.github.com/repos/" + defaultReleaseRepo + "/releases/latest"
	}
	client := &http.Client{Timeout: timeout}
	req, err := http.NewRequest(http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "agentcote-cli")

	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("release check: status %d", resp.StatusCode)
	}

	var payload struct {
		TagName          string `json:"tag_name"`
		LatestCLIVersion string `json:"latest_cli_version"`
		Version          string `json:"version"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "", fmt.Errorf("release check decode: %w", err)
	}
	for _, v := range []string{payload.TagName, payload.LatestCLIVersion, payload.Version} {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed, nil
		}
	}
	return "", fmt.Errorf("release check: no version field in response")
}

// DownloadBytes fetches up to maxBytes from rawURL with a 30s timeout.
func DownloadBytes(rawURL string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	client := &http.Client{Timeout: updateDownloadTimout}
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "agentcote-cli")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("download %s: status %d", rawURL, resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("download %s: exceeds maximum allowed size (%d bytes)", rawURL, maxBytes)
	}
	return data, nil
}
