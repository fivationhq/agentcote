package itest

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// A newer CLI must get a 404 for an API route this hub lacks, not the dashboard page,
// and dashboard files must be revalidated so a deploy shows up on the next load.
func TestUnknownAPIRouteIs404AndDashboardIsRevalidated(t *testing.T) {
	hub := startHub(t)
	get := func(path string) (*http.Response, string) {
		resp, err := http.Get(hub.URL + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, string(b)
	}
	if resp, body := get("/api/cote/no-such-route"); resp.StatusCode != http.StatusNotFound || strings.HasPrefix(strings.TrimSpace(body), "<") {
		t.Fatalf("unknown API route: %d %.60q", resp.StatusCode, body)
	}
	for _, p := range []string{"/", "/app.js"} {
		if resp, _ := get(p); resp.StatusCode != http.StatusOK || resp.Header.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s: %d Cache-Control=%q", p, resp.StatusCode, resp.Header.Get("Cache-Control"))
		}
	}
	resp, body := get("/api/cote/version")
	var v struct {
		ServerVersion string `json:"server_version"`
	}
	if resp.StatusCode != http.StatusOK || json.Unmarshal([]byte(body), &v) != nil || v.ServerVersion == "" || v.ServerVersion == "1.0.0" {
		t.Fatalf("version: %d %s", resp.StatusCode, body)
	}
}
