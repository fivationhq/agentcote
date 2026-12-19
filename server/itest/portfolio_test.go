package itest

import (
	"encoding/json"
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

func patch(t *testing.T, hub *Hub, col, id string, body map[string]any) {
	t.Helper()
	if st, b := hub.Super.Do(http.MethodPatch, "/api/collections/"+col+"/records/"+id, body); st != 200 {
		t.Fatalf("patch %s: %d %v", col, st, b)
	}
}

// seedEntry creates a project and sets its portfolio entry and source to the given values.
func seedEntry(t *testing.T, hub *Hub, ws, key string, item, src map[string]any) (itemID, srcID, projID string) {
	t.Helper()
	projID = mustCreate(t, hub.Super, "projects", map[string]any{"workspace": ws, "key": key, "title": key, "env": "dev"})
	s, i := source(t, hub, ws, key)
	itemID, srcID = i["id"].(string), s["id"].(string)
	if item != nil {
		patch(t, hub, "portfolio", itemID, item)
	}
	if src != nil {
		patch(t, hub, "portfolio_sources", srcID, src)
	}
	return
}

func getPortfolio(t *testing.T, c *Client, query string) map[string]any {
	t.Helper()
	st, b := c.Do(http.MethodGet, "/api/cote/portfolio"+query, nil)
	if st != 200 {
		t.Fatalf("portfolio: %d %v", st, b)
	}
	return b
}

// entry finds one project by title in a list of the portfolio response, or nil.
func entry(p map[string]any, list, title string) map[string]any {
	for _, it := range p[list].([]any) {
		if m := it.(map[string]any); m["title"] == title {
			return m
		}
	}
	return nil
}

func TestPortfolioCountsAddUp(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	year := time.Now().UTC().Format("2006")
	start := year + "-01-01"
	on := map[string]any{"started_on": start, "last_work_at": ago(time.Hour)}
	seedEntry(t, hub, ws, "demo-active", nil, on)
	seedEntry(t, hub, ws, "demo-quiet", map[string]any{"state_at": ago(days(90))}, map[string]any{"started_on": start, "last_work_at": ago(days(40))})
	for _, s := range []string{"paused", "dropped", "done", "hidden"} {
		seedEntry(t, hub, ws, "demo-"+s, map[string]any{"state": s}, on)
	}
	seedEntry(t, hub, ws, "demo-unknown", nil, map[string]any{"started_on": "", "last_work_at": ago(time.Hour)})
	seedEntry(t, hub, ws, "demo-lastyear", nil, map[string]any{"started_on": "2020-05-01", "last_work_at": ago(time.Hour)})

	p := getPortfolio(t, owner, "?year="+year)
	c := p["counts"].(map[string]any)
	if c["started"] != 5.0 || p["unknown_start"] != 1.0 {
		t.Fatalf("started %v unknown %v", c["started"], p["unknown_start"])
	}
	for _, k := range []string{"active", "quiet", "paused", "dropped", "done"} {
		if c[k] != 1.0 {
			t.Errorf("count %s = %v", k, c[k])
		}
	}
	if entry(p, "projects", "demo-lastyear") != nil || entry(p, "projects", "demo-unknown") != nil {
		t.Error("the year filter let other projects in")
	}
	if entry(p, "projects", "demo-hidden") == nil || entry(p, "stopped", "demo-hidden") != nil {
		t.Error("hidden projects belong in projects only")
	}
	if y := p["years"].([]any); len(y) != 2 || y[0] != year || y[1] != "2020" {
		t.Errorf("years %v", y)
	}
	all := getPortfolio(t, owner, "")
	if all["counts"].(map[string]any)["started"] != 6.0 || entry(all, "projects", "demo-unknown") == nil {
		t.Errorf("all years: %v", all["counts"])
	}
	if entry(getPortfolio(t, owner, "?year=2020"), "stopped", "demo-dropped") == nil {
		t.Error("stopped projects must not follow the year")
	}
	if st, b := owner.Do(http.MethodGet, "/api/cote/portfolio?year=20x6", nil); st != 400 || b["error"] != "invalid_year" {
		t.Errorf("bad year: %d %v", st, b)
	}
}

func TestPortfolioAsks(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	cases := []struct {
		key, state, stateAt, lastWork, askAfter string
		archived, proposal                      bool
		want                                    any
	}{
		{"demo-busy", "active", ago(days(60)), ago(days(29)), "", false, false, nil},
		{"demo-quiet", "active", ago(days(60)), ago(days(31)), "", false, false, "quiet"},
		{"demo-never-worked", "active", ago(days(31)), "", "", false, false, "quiet"},
		{"demo-new", "active", ago(days(2)), "", "", false, false, nil},
		{"demo-continued", "active", ago(days(60)), ago(days(31)), ago(-days(5)), false, false, nil},
		{"demo-continued-over", "active", ago(days(90)), ago(days(61)), ago(days(1)), false, false, "quiet"},
		{"demo-archived", "active", ago(days(60)), ago(days(2)), "", true, false, "archived"},
		{"demo-drop-23h", "dropped", ago(days(2)), ago(days(2) - 23*time.Hour), "", false, false, nil},
		{"demo-drop-25h", "dropped", ago(days(2)), ago(days(2) - 25*time.Hour), "", false, false, "revive"},
		{"demo-pause-dismissed", "paused", ago(days(9)), ago(days(2)), ago(days(1)), false, false, nil},
		{"demo-done", "done", ago(days(9)), ago(days(2)), "", false, false, nil},
		{"demo-hidden", "hidden", ago(days(90)), ago(days(80)), "", false, true, nil},
		{"demo-proposal", "active", ago(days(60)), ago(days(31)), "", false, true, "proposal"},
	}
	for _, c := range cases {
		item := map[string]any{"state": c.state, "state_at": c.stateAt, "ask_after": c.askAfter}
		if c.proposal {
			item["proposal"] = map[string]any{"state": "done", "at": ago(time.Hour)}
		}
		_, _, proj := seedEntry(t, hub, ws, c.key, item, map[string]any{"last_work_at": c.lastWork})
		if c.archived {
			patch(t, hub, "projects", proj, map[string]any{"archived": true})
		}
	}
	p := getPortfolio(t, owner, "")
	for _, c := range cases {
		got := entry(p, "needs_answer", c.key)
		if c.want == nil && got != nil || c.want != nil && (got == nil || got["ask"] != c.want) {
			t.Errorf("%s: want ask %v, got %v", c.key, c.want, got)
		}
	}
}

func TestPortfolioSharedDayCountsOnce(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	item, srcA, _ := seedEntry(t, hub, ws, "demo-api", nil, map[string]any{"started_on": "2026-02-01"})
	_, srcB, _ := seedEntry(t, hub, ws, "demo-web", nil, map[string]any{"item": item, "started_on": "2026-03-01"})
	for _, d := range [][2]string{{srcA, "2026-03-01"}, {srcB, "2026-03-01"}, {srcB, "2026-03-04"}} {
		mustCreate(t, hub.Super, "work_days", map[string]any{"source": d[0], "day": d[1]})
	}
	e := entry(getPortfolio(t, owner, ""), "projects", "demo-api")
	if e == nil || e["work_days"] != 2.0 || e["first_day"] != "2026-03-01" || e["last_day"] != "2026-03-04" || e["started_on"] != "2026-02-01" || len(e["repos"].([]any)) != 2 {
		t.Fatalf("entry %v", e)
	}
}

func TestPortfolioFollowsRenames(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	_, _, proj := seedEntry(t, hub, ws, "demo-api", nil, nil)
	patch(t, hub, "projects", proj, map[string]any{"title": "Booking app"})
	patch(t, hub, "workspaces", ws, map[string]any{"name": "Globex"})
	if e := entry(getPortfolio(t, owner, ""), "projects", "Booking app"); e == nil || e["workspace"] != "Globex" {
		t.Fatalf("entry %v", e)
	}
}

func TestPortfolioIsOwnerOnly(t *testing.T) {
	hub := startHub(t)
	node, _ := hub.NewNode(t, newWorkspace(t, hub, "Acme"))
	for name, c := range map[string]*Client{"node": node, "anonymous": hub.Anon} {
		if st, b := c.Do(http.MethodGet, "/api/cote/portfolio", nil); st != 401 && st != 403 {
			t.Errorf("%s: %d %v", name, st, b)
		}
	}
}

func TestPortfolioSurvivesRetention(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{"COTE_TEST": "1", "COTE_RETENTION_DAYS": "30"})
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, nodeID := hub.NewNode(t, ws)
	sendEvent(t, node, "demo-api", "status")
	sendEvent(t, node, "demo-api", "session.end")
	for _, ev := range listRecs(t, hub, "events", "id!=''") {
		patch(t, hub, "events", ev["id"].(string), map[string]any{"at": ago(days(60))})
	}
	before, _ := json.Marshal(getPortfolio(t, owner, ""))
	runCron(t, hub)
	if n := len(listRecs(t, hub, "events", "id!=''")); n != 0 {
		t.Fatalf("retention kept %d events", n)
	}
	patch(t, hub, "nodes", nodeID, map[string]any{"revoked": true})
	if st, b := owner.Do(http.MethodPost, "/api/cote/nodes/prune-revoked", nil); st != 200 {
		t.Fatalf("prune: %d %v", st, b)
	}
	if n := len(listRecs(t, hub, "sessions", "id!=''")); n != 0 {
		t.Fatalf("prune kept %d sessions", n)
	}
	if after, _ := json.Marshal(getPortfolio(t, owner, "")); string(after) != string(before) {
		t.Fatalf("changed:\n%s\n%s", before, after)
	}
}
