package itest

// Temporary, untracked: seeds a hub for a manual browser check. Delete after use.

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"
	"time"
)

func TestZZBrowse(t *testing.T) {
	out := os.Getenv("COTE_BROWSE_OUT")
	if out == "" {
		t.Skip("manual browser check only")
	}
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	ws2 := mustCreate(t, owner, "workspaces", map[string]any{"name": "Globex", "status_interval_min": 15})
	mustCreate(t, owner, "projects", map[string]any{"title": "demo-api", "key": "demo-api", "workspace": ws, "sensitivity": "standard"})
	mustCreate(t, owner, "projects", map[string]any{"title": "demo-private", "key": "demo-private", "workspace": ws2})
	n1, _ := hub.NewNode(t, ws)
	n2, _ := hub.NewNode(t, ws2)
	const instB = "fedcba9876543210fedcba9876543210"
	resets := time.Now().Add(5 * 24 * time.Hour).UTC().Format(time.RFC3339)
	report(n1, instA, map[string]any{
		"hardware":     map[string]any{"os": "darwin", "cpus": 8, "ram_gb": 32},
		"local_models": []any{map[string]any{"runtime": "ollama", "name": "demo-model", "loaded": true}},
		"quotas":       []any{map[string]any{"harness": "claude-code", "plan": "Max", "remaining_pct": 40, "reset_at": resets}},
		"session_items": []any{map[string]any{"category": "cloud", "name": "Demo Colab", "credits": "84 CU", "in_use": true}},
		"machine_policy": map[string]any{"collab_ceiling": "info", "remote_collab_change": "confirm", "require_signed": true},
	})
	report(n2, instB, map[string]any{
		"hardware": map[string]any{"os": "linux", "cpus": 16, "ram_gb": 64, "gpus": []any{map[string]any{"name": "Demo GPU", "vram_gb": 24}}},
		"quotas":   []any{map[string]any{"harness": "codex", "plan": "Pro", "remaining_pct": 0}},
	})
	_, me := owner.Do(http.MethodGet, "/api/collections/users/records?perPage=1", nil)
	rec := map[string]any{}
	if items, _ := me["items"].([]any); len(items) > 0 {
		rec, _ = items[0].(map[string]any)
	}
	b, _ := json.Marshal(map[string]any{"url": hub.URL, "token": owner.token, "record": rec})
	if err := os.WriteFile(out, b, 0o600); err != nil {
		t.Fatal(err)
	}
	stop := out + ".stop"
	for i := 0; i < 900; i++ {
		if _, err := os.Stat(stop); err == nil {
			return
		}
		time.Sleep(time.Second)
	}
}
