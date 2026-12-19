package itest

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const pbTime = "2006-01-02 15:04:05.000Z"

// ago returns a PocketBase timestamp d before now.
func ago(d time.Duration) string { return time.Now().UTC().Add(-d).Format(pbTime) }

func days(n int) time.Duration { return time.Duration(n) * 24 * time.Hour }

func newWorkspace(t *testing.T, hub *Hub, name string) string {
	t.Helper()
	return mustCreate(t, hub.Super, "workspaces", map[string]any{"name": name, "color": "#3366ff", "status_interval_min": 15})
}

func sendEvent(t *testing.T, node *Client, key, evType string) map[string]any {
	t.Helper()
	st, b := node.Do(http.MethodPost, "/api/cote/event", map[string]any{
		"harness_session_id": "demo-session", "project_key": key, "type": evType, "payload": map[string]any{"text": "demo"},
	})
	if st != 200 {
		t.Fatalf("event %s %s: %d %v", key, evType, st, b)
	}
	return b
}

// source returns the single portfolio_sources row for a key, with its item.
func source(t *testing.T, hub *Hub, wsID, key string) (src, item map[string]any) {
	t.Helper()
	r := listRecs(t, hub, "portfolio_sources", "workspace_id='"+wsID+"' && key='"+key+"'")
	if len(r) != 1 {
		t.Fatalf("want 1 source for %s, got %d", key, len(r))
	}
	it := listRecs(t, hub, "portfolio", "id='"+r[0]["item"].(string)+"'")
	if len(it) != 1 {
		t.Fatalf("want 1 portfolio item for %s, got %d", key, len(it))
	}
	return r[0], it[0]
}

func TestPortfolioCreatedForEveryNewProject(t *testing.T) {
	hub := startHub(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	if st, b := node.Do(http.MethodPost, "/api/cote/project", map[string]any{"key": "demo-add"}); st != 200 {
		t.Fatalf("add: %d %v", st, b)
	}
	sendEvent(t, node, "demo-event", "session.start")
	mustCreate(t, hub.Super, "projects", map[string]any{"workspace": ws, "key": "demo-api", "title": "Demo", "env": "dev"})

	today := time.Now().UTC().Format("2006-01-02")
	for _, key := range []string{"demo-add", "demo-event", "demo-api"} {
		src, item := source(t, hub, ws, key)
		if src["started_on"] != today || src["started_estimated"] != false {
			t.Errorf("%s: start %v estimated %v", key, src["started_on"], src["started_estimated"])
		}
		if item["state"] != "active" || item["state_at"] == "" || item["workspace_name"] != "Acme" || item["title"] != "" {
			t.Errorf("%s: item %v", key, item)
		}
		log := listRecs(t, hub, "portfolio_log", "item='"+item["id"].(string)+"'")
		if len(log) != 1 || log[0]["type"] != "started" || log[0]["source"] != "hub" {
			t.Errorf("%s: log %v", key, log)
		}
	}
}

func TestWorkDaysCountOnlyWork(t *testing.T) {
	hub := startHub(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	for _, ev := range []string{"session.start", "heartbeat", "error", "session.end"} {
		sendEvent(t, node, "demo-api", ev)
	}
	src, _ := source(t, hub, ws, "demo-api")
	if src["last_work_at"] != "" || len(listRecs(t, hub, "work_days", "id!=''")) != 0 {
		t.Fatalf("non-work events counted: %v", src)
	}
	sendEvent(t, node, "demo-api", "status")
	sendEvent(t, node, "demo-api", "status")
	src, _ = source(t, hub, ws, "demo-api")
	wd := listRecs(t, hub, "work_days", "id!=''")
	if len(wd) != 1 || wd[0]["source"] != src["id"] || wd[0]["day"] != time.Now().UTC().Format("2006-01-02") {
		t.Fatalf("work days: %v", wd)
	}
	if src["last_work_at"] == "" {
		t.Fatal("last_work_at not set")
	}
	for _, ev := range []string{"turn.end", "question", "permission.request"} {
		key := "demo-" + strings.ReplaceAll(ev, ".", "-")
		sendEvent(t, node, key, ev)
		if s, _ := source(t, hub, ws, key); s["last_work_at"] == "" {
			t.Errorf("%s did not count as work", ev)
		}
	}
}

func TestPortfolioUpgrade(t *testing.T) {
	data := t.TempDir()
	oldMig := filepath.Join(t.TempDir(), "migrations")
	if err := os.CopyFS(oldMig, os.DirFS(filepath.Join("..", "pb_migrations"))); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(oldMig, "a07_portfolio.js")); err != nil {
		t.Fatal(err)
	}
	hub := startHubAt(t, data, oldMig, t.TempDir(), nil)
	ws := newWorkspace(t, hub, "Acme")
	_, nodeID := hub.NewNode(t, ws)
	proj := func(key string, archived bool) string {
		return mustCreate(t, hub.Super, "projects", map[string]any{"workspace": ws, "key": key, "title": key, "env": "dev", "archived": archived})
	}
	sess := func(projID, hsid, last string) string {
		return mustCreate(t, hub.Super, "sessions", map[string]any{"node": nodeID, "project": projID, "harness_session_id": hsid, "state": "ended", "last_event_at": last})
	}
	s := sess(proj("demo-api", false), "s1", "2026-11-09 10:00:00.000Z")
	for _, ev := range [][2]string{{"status", "2026-11-02 10:00:00.000Z"}, {"status", "2026-11-05 09:00:00.000Z"}, {"status", "2026-11-05 10:00:00.000Z"}, {"heartbeat", "2026-11-09 10:00:00.000Z"}} {
		mustCreate(t, hub.Super, "events", map[string]any{"session": s, "type": ev[0], "at": ev[1], "payload": map[string]any{"a": 1}})
	}
	sess(proj("demo-old", true), "s2", "2026-06-01 10:00:00.000Z")
	proj("demo-empty", false)
	hub.Close()

	hub = startHubAt(t, data, filepath.Join("..", "pb_migrations"), filepath.Join("..", "pb_hooks"), nil)
	for _, c := range []struct {
		key, start string
		estimated  bool
		days       int
		last       string
	}{
		{"demo-api", "2026-11-02", true, 2, "2026-11-05 10:00:00.000Z"},
		{"demo-old", "", false, 0, "2026-06-01 10:00:00.000Z"},
		{"demo-empty", "", false, 0, ""},
	} {
		src, item := source(t, hub, ws, c.key)
		n := len(listRecs(t, hub, "work_days", "source='"+src["id"].(string)+"'"))
		if src["started_on"] != c.start || src["started_estimated"] != c.estimated || n != c.days || src["last_work_at"] != c.last {
			t.Errorf("%s: source %v, %d work days", c.key, src, n)
		}
		if item["state"] != "active" || item["state_at"] != c.last || item["workspace_name"] != "Acme" {
			t.Errorf("%s: item %v", c.key, item)
		}
	}
	if n := len(listRecs(t, hub, "portfolio", "id!=''")); n != 3 {
		t.Errorf("want 3 items, got %d", n)
	}
}
