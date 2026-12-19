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

// post sends a portfolio request and fails unless the status and error match ("" for none).
func post(t *testing.T, c *Client, route string, body map[string]any, wantStatus int, wantErr string) map[string]any {
	t.Helper()
	st, b := c.Do(http.MethodPost, "/api/cote/portfolio/"+route, body)
	got, _ := b["error"].(string)
	if st != wantStatus || got != wantErr {
		t.Fatalf("%s %v: want %d %q, got %d %v", route, body, wantStatus, wantErr, st, b)
	}
	return b
}

func TestPortfolioStateChanges(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	id, _, proj := seedEntry(t, hub, ws, "demo-api", map[string]any{"ask_after": ago(-days(3)), "proposal": map[string]any{"state": "done", "at": ago(0)}}, nil)
	set := func(body map[string]any) map[string]any {
		body["id"], body["action"] = id, "set"
		post(t, owner, "state", body, 200, "")
		_, item := source(t, hub, ws, "demo-api")
		return item
	}
	it := set(map[string]any{"state": "paused", "reason": "waiting", "note": "Waiting on the client"})
	if it["state"] != "paused" || it["reason"] != "waiting" || it["note"] != "Waiting on the client" || it["ask_after"] != "" || it["proposal"] != nil {
		t.Fatalf("paused: %v", it)
	}
	set(map[string]any{"state": "dropped", "reason": "too_hard"})
	if it = set(map[string]any{"state": "done", "reason": "too_hard"}); it["reason"] != "" {
		t.Errorf("done kept a reason: %v", it)
	}
	set(map[string]any{"state": "hidden"})
	patch(t, hub, "projects", proj, map[string]any{"archived": true})
	if it = set(map[string]any{"state": "active"}); it["state"] != "active" || it["note"] != "" {
		t.Errorf("revived: %v", it)
	}
	if b := sendEvent(t, node, "demo-api", "status"); b["ignored_archived"] == true || b["event_id"] == nil || b["event_id"] == "" {
		t.Errorf("event after revive: %v", b)
	}
	got := map[string]int{}
	for _, l := range listRecs(t, hub, "portfolio_log", "item='"+id+"' && source='owner'") {
		got[l["type"].(string)]++
	}
	for _, typ := range []string{"paused", "dropped", "done", "hidden", "revived"} {
		if got[typ] != 1 {
			t.Errorf("log %s: %d", typ, got[typ])
		}
	}
	for _, a := range listRecs(t, hub, "audit_logs", "action~'portfolio'") {
		if strings.Contains(a["detail"].(string), "client") {
			t.Errorf("audit log holds the note: %v", a)
		}
	}
}

func TestPortfolioStateRejects(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	id, _, _ := seedEntry(t, hub, ws, "demo-api", nil, nil)
	gone, _, proj := seedEntry(t, hub, ws, "demo-gone", map[string]any{"state": "dropped", "reason": "other", "title": "Demo gone"}, nil)
	deleteProject(t, owner, proj, map[string]any{"keep_history": true})
	type m = map[string]any
	post(t, owner, "state", m{"id": "nope", "action": "set", "state": "done"}, 404, "not_found")
	post(t, owner, "state", m{"id": id, "action": "jump"}, 400, "invalid_action")
	post(t, owner, "state", m{"id": id, "action": "set", "state": "lost"}, 400, "invalid_state")
	post(t, owner, "state", m{"id": id, "action": "set", "state": "active"}, 400, "invalid_state")
	post(t, owner, "state", m{"id": id, "action": "set", "state": "paused"}, 400, "reason_required")
	post(t, owner, "state", m{"id": id, "action": "set", "state": "dropped", "reason": "bored"}, 400, "invalid_reason")
	post(t, owner, "state", m{"id": id, "action": "confirm", "proposal_at": "x"}, 409, "proposal_changed")
	post(t, owner, "state", m{"id": gone, "action": "set", "state": "active"}, 409, "no_repo")
	post(t, owner, "state", m{"id": gone, "action": "continue"}, 400, "invalid_state")
	post(t, owner, "edit", m{"id": id, "started_on": "2026-02-30"}, 400, "invalid_date")
	post(t, owner, "edit", m{"id": id, "started_on": "2999-01-01"}, 400, "invalid_date")
	post(t, owner, "edit", m{"id": gone, "title": " "}, 400, "title_required")
	post(t, node, "propose", m{"project_key": "demo-api", "state": "active"}, 400, "invalid_state")
	post(t, node, "propose", m{"project_key": "demo-api", "state": "hidden"}, 400, "invalid_state")
	post(t, node, "propose", m{"project_key": "demo-api", "state": "done", "reason": "bored"}, 400, "invalid_reason")
	post(t, node, "propose", m{"project_key": "demo-nope", "state": "done"}, 404, "project_not_found")
	post(t, node, "propose", m{"project_key": "demo-gone", "state": "done"}, 404, "project_not_found")
	for _, route := range []string{"state", "edit"} {
		if st, _ := node.Do(http.MethodPost, "/api/cote/portfolio/"+route, m{"id": id, "action": "set", "state": "done", "title": "x"}); st != 401 && st != 403 {
			t.Errorf("node reached %s: %d", route, st)
		}
	}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/portfolio/propose", m{"project_key": "demo-api", "state": "done"}); st != 401 && st != 403 {
		t.Errorf("anonymous reached propose: %d", st)
	}
	if _, it := source(t, hub, ws, "demo-api"); it["state"] != "active" || it["proposal"] != nil {
		t.Errorf("a refused request changed the entry: %v", it)
	}
}

func TestPortfolioEdit(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	id, _, _ := seedEntry(t, hub, ws, "demo-api", nil, map[string]any{"started_on": "2026-03-01", "started_estimated": true})
	post(t, owner, "edit", map[string]any{"id": id, "title": "Booking app", "started_on": "2026-01-12", "note": "First client project"}, 200, "")
	e := entry(getPortfolio(t, owner, ""), "projects", "Booking app")
	if e == nil || e["started_on"] != "2026-01-12" || e["started_estimated"] != false || e["note"] != "First client project" {
		t.Fatalf("edited: %v", e)
	}
	post(t, owner, "edit", map[string]any{"id": id, "title": "", "started_on": ""}, 200, "")
	e = entry(getPortfolio(t, owner, ""), "projects", "demo-api")
	if e == nil || e["started_on"] != "2026-03-01" || e["started_estimated"] != true || e["note"] != "First client project" {
		t.Fatalf("reset: %v", e)
	}
}

func TestProposalNeedsOwner(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	id, _, _ := seedEntry(t, hub, ws, "demo-api", nil, nil)
	if b := post(t, node, "propose", map[string]any{"project_key": "demo-api", "state": "dropped", "note": "User said to stop"}, 200, ""); len(b) != 1 || b["ok"] != true {
		t.Fatalf("propose must return only ok: %v", b)
	}
	e := entry(getPortfolio(t, owner, ""), "needs_answer", "demo-api")
	if e == nil || e["ask"] != "proposal" || e["state"] != "active" {
		t.Fatalf("entry %v", e)
	}
	p := e["proposal"].(map[string]any)
	if p["machine"] == "" || p["note"] != "User said to stop" {
		t.Errorf("proposal %v", p)
	}
	confirm := map[string]any{"id": id, "action": "confirm", "proposal_at": p["at"]}
	post(t, owner, "state", confirm, 400, "reason_required")
	confirm["reason"] = "no_time"
	post(t, owner, "state", confirm, 200, "")
	_, it := source(t, hub, ws, "demo-api")
	if it["state"] != "dropped" || it["reason"] != "no_time" || it["note"] != "User said to stop" || it["proposal"] != nil {
		t.Fatalf("confirmed: %v", it)
	}
	if l := listRecs(t, hub, "portfolio_log", "item='"+id+"' && type='dropped'"); len(l) != 1 || l[0]["source"] != "session" {
		t.Errorf("log %v", l)
	}
}

func TestProposalReplacedBeforeConfirm(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	id, _, _ := seedEntry(t, hub, ws, "demo-api", nil, nil)
	post(t, node, "propose", map[string]any{"project_key": "demo-api", "state": "done", "note": "Shipped"}, 200, "")
	seen := entry(getPortfolio(t, owner, ""), "needs_answer", "demo-api")["proposal"].(map[string]any)["at"]
	time.Sleep(5 * time.Millisecond)
	post(t, node, "propose", map[string]any{"project_key": "demo-api", "state": "dropped", "reason": "other"}, 200, "")
	post(t, owner, "state", map[string]any{"id": id, "action": "confirm", "proposal_at": seen}, 409, "proposal_changed")
	post(t, owner, "state", map[string]any{"id": id, "action": "dismiss", "proposal_at": seen}, 409, "proposal_changed")
	if _, it := source(t, hub, ws, "demo-api"); it["state"] != "active" || it["proposal"] == nil {
		t.Fatalf("entry changed: %v", it)
	}
}

func TestProposalStaysInWorkspace(t *testing.T) {
	hub := startHub(t)
	acme, globex := newWorkspace(t, hub, "Acme"), newWorkspace(t, hub, "Globex")
	nodeG, _ := hub.NewNode(t, globex)
	seedEntry(t, hub, acme, "demo-api", nil, nil)
	post(t, nodeG, "propose", map[string]any{"project_key": "demo-api", "state": "done"}, 404, "project_not_found")
	seedEntry(t, hub, globex, "demo-api", nil, nil)
	post(t, nodeG, "propose", map[string]any{"project_key": "demo-api", "state": "done"}, 200, "")
	if _, it := source(t, hub, acme, "demo-api"); it["proposal"] != nil {
		t.Fatalf("the other workspace's entry got the proposal: %v", it)
	}
}

func TestPortfolioRejectsSecrets(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	id, _, _ := seedEntry(t, hub, ws, "demo-api", nil, nil)
	secret := "key sk-" + strings.Repeat("a", 24)
	post(t, owner, "state", map[string]any{"id": id, "action": "set", "state": "done", "note": secret}, 400, "secret_rejected")
	post(t, owner, "edit", map[string]any{"id": id, "note": secret}, 400, "secret_rejected")
	post(t, owner, "edit", map[string]any{"id": id, "title": secret}, 400, "secret_rejected")
	post(t, node, "propose", map[string]any{"project_key": "demo-api", "state": "done", "note": secret}, 400, "secret_rejected")
}

func TestContinueAndDismiss(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	quiet, _, _ := seedEntry(t, hub, ws, "demo-quiet", map[string]any{"state_at": ago(days(90))}, map[string]any{"last_work_at": ago(days(40))})
	back, backSrc, _ := seedEntry(t, hub, ws, "demo-back", map[string]any{"state": "dropped", "reason": "other", "state_at": ago(days(9))}, map[string]any{"last_work_at": ago(days(1))})
	asked := func(title string) bool { return entry(getPortfolio(t, owner, ""), "needs_answer", title) != nil }
	if !asked("demo-quiet") || !asked("demo-back") {
		t.Fatal("expected two questions")
	}
	post(t, owner, "state", map[string]any{"id": quiet, "action": "continue"}, 200, "")
	post(t, owner, "state", map[string]any{"id": back, "action": "dismiss"}, 200, "")
	if asked("demo-quiet") || asked("demo-back") {
		t.Fatal("an answered question is still listed")
	}
	_, it := source(t, hub, ws, "demo-quiet")
	if d := time.Until(parsePBTime(t, it["ask_after"])); d < days(30)-time.Hour || d > days(30) {
		t.Errorf("continue waits %v", d)
	}
	// Time passes: move the answers back instead of waiting.
	patch(t, hub, "portfolio", quiet, map[string]any{"ask_after": ago(time.Minute)})
	patch(t, hub, "portfolio", back, map[string]any{"ask_after": ago(days(1))})
	patch(t, hub, "portfolio_sources", backSrc, map[string]any{"last_work_at": ago(time.Hour)})
	if !asked("demo-quiet") || !asked("demo-back") {
		t.Error("the questions did not come back")
	}
}

func TestJoinKeepsFirst(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	into, _, _ := seedEntry(t, hub, ws, "demo-api", map[string]any{"state": "paused", "reason": "waiting"}, map[string]any{"started_on": "2026-03-01"})
	from, _, _ := seedEntry(t, hub, ws, "demo-web", nil, map[string]any{"started_on": "2026-02-01"})
	post(t, owner, "join", map[string]any{"into": into, "from": from}, 200, "")
	p := getPortfolio(t, owner, "")
	e := entry(p, "projects", "demo-api")
	if len(p["projects"].([]any)) != 1 || e == nil || e["id"] != into || e["state"] != "paused" || e["started_on"] != "2026-02-01" || len(e["repos"].([]any)) != 2 {
		t.Fatalf("joined: %v", p["projects"])
	}
	types := map[any]int{}
	for _, l := range e["log"].([]any) {
		types[l.(map[string]any)["type"]]++
	}
	if types["started"] != 2 || types["joined"] != 1 {
		t.Errorf("log %v", types)
	}

	// A start date the owner typed in on the second project is not lost.
	third, _, _ := seedEntry(t, hub, ws, "demo-docs", map[string]any{"started_on": "2025-11-20"}, map[string]any{"started_on": "2026-04-01"})
	post(t, owner, "join", map[string]any{"into": into, "from": third}, 200, "")
	if e = entry(getPortfolio(t, owner, ""), "projects", "demo-api"); e["started_on"] != "2025-11-20" {
		t.Errorf("owner start lost: %v", e["started_on"])
	}
	post(t, owner, "join", map[string]any{"into": into, "from": into}, 400, "same_project")
	post(t, owner, "join", map[string]any{"into": into, "from": "nope"}, 404, "not_found")
}

func TestJoinThenSplitRestoresRepos(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	a, srcA, _ := seedEntry(t, hub, ws, "demo-api", map[string]any{"state": "paused", "reason": "waiting", "note": "Demo note"}, map[string]any{"started_on": "2026-03-01"})
	b, srcB, _ := seedEntry(t, hub, ws, "demo-web", nil, map[string]any{"started_on": "2026-02-01", "started_estimated": true})
	for _, d := range [][2]string{{srcA, "2026-03-01"}, {srcA, "2026-03-02"}, {srcB, "2026-02-01"}} {
		mustCreate(t, hub.Super, "work_days", map[string]any{"source": d[0], "day": d[1]})
	}
	post(t, owner, "join", map[string]any{"into": a, "from": b}, 200, "")
	res := post(t, owner, "split", map[string]any{"id": a, "key": "demo-web"}, 200, "")

	p := getPortfolio(t, owner, "")
	api, web := entry(p, "projects", "demo-api"), entry(p, "projects", "demo-web")
	if api == nil || web == nil || web["id"] != res["id"] || len(p["projects"].([]any)) != 2 {
		t.Fatalf("split: %v %v", res, p["projects"])
	}
	if api["started_on"] != "2026-03-01" || api["work_days"] != 2.0 || api["note"] != "Demo note" {
		t.Errorf("api %v", api)
	}
	if web["started_on"] != "2026-02-01" || web["started_estimated"] != true || web["work_days"] != 1.0 || web["state"] != "paused" || web["reason"] != "waiting" || web["note"] != "" {
		t.Errorf("web %v", web)
	}
	post(t, owner, "split", map[string]any{"id": a, "key": "demo-api"}, 409, "only_repo")
	post(t, owner, "split", map[string]any{"id": a, "key": "demo-nope"}, 404, "not_found")
}

func TestJoinAcrossWorkspacesRefused(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	acme, globex := newWorkspace(t, hub, "Acme"), newWorkspace(t, hub, "Globex")
	node, _ := hub.NewNode(t, acme)
	a, _, _ := seedEntry(t, hub, acme, "demo-api", nil, nil)
	b, _, _ := seedEntry(t, hub, globex, "demo-web", nil, nil)
	post(t, owner, "join", map[string]any{"into": a, "from": b}, 409, "different_workspace")
	if n := len(getPortfolio(t, owner, "")["projects"].([]any)); n != 2 {
		t.Errorf("%d projects after a refused join", n)
	}
	for _, route := range []string{"join", "split"} {
		if st, _ := node.Do(http.MethodPost, "/api/cote/portfolio/"+route, map[string]any{"into": a, "from": a, "id": a, "key": "demo-api"}); st != 401 && st != 403 {
			t.Errorf("node reached %s: %d", route, st)
		}
	}
}

// demo-web is open to its workspace and has a private room; demo-api is tried isolated and open.
func TestJoinDoesNotOpenAccess(t *testing.T) {
	for _, sensitivity := range []string{"isolated", "standard"} {
		t.Run(sensitivity, func(t *testing.T) { joinDoesNotOpenAccess(t, sensitivity) })
	}
}

func joinDoesNotOpenAccess(t *testing.T, sensitivity string) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	nodeA, _ := hub.NewNode(t, ws)
	nodeB, _ := hub.NewNode(t, ws)
	sendEvent(t, nodeA, "demo-api", "status")
	sendEvent(t, nodeB, "demo-web", "status")
	_, api := source(t, hub, ws, "demo-api")
	_, web := source(t, hub, ws, "demo-web")
	webProj := listRecs(t, hub, "projects", "key='demo-web'")[0]["id"].(string)
	patch(t, hub, "projects", webProj, map[string]any{"sensitivity": "standard"})
	patch(t, hub, "projects", listRecs(t, hub, "projects", "key='demo-api'")[0]["id"].(string), map[string]any{"sensitivity": sensitivity})
	room := mustCreate(t, hub.Super, "rooms", map[string]any{"workspace": ws, "kind": "group", "name": "web-team", "policy": "open", "turn_budget": 15})
	mustCreate(t, hub.Super, "room_members", map[string]any{"room": room, "project": webProj, "harness": "any", "member_kind": "project"})
	if st, b := nodeB.Do(http.MethodPost, "/api/cote/claim", map[string]any{"project_key": "demo-web", "session_id": "demo-session", "resource": "path:web.go", "ttl_min": 30}); st != 200 {
		t.Fatalf("claim: %d %v", st, b)
	}

	q := "?project_key=demo-api&session_id=demo-session"
	look := func() string {
		out := ""
		for _, path := range []string{"/api/cote/chat/rooms" + q, "/api/cote/chat/messages" + q + "&room=web-team", "/api/cote/chat/members" + q + "&room=web-team",
			"/api/cote/peers" + q, "/api/cote/claims" + q, "/api/cote/memory" + q, "/api/collections/projects/records?sort=key"} {
			st, b := nodeA.Do(http.MethodGet, path, nil)
			if st == 404 && b["error"] == nil {
				t.Fatalf("no such route: %s", path)
			}
			j, _ := json.Marshal(b)
			out += http.StatusText(st) + " " + path + " " + string(j) + "\n"
		}
		return out
	}
	before := look()
	if strings.Contains(before, `"name":"web-team"`) || strings.Contains(before, "web.go") != (sensitivity == "standard") {
		t.Fatalf("fixture leaks before the join:\n%s", before)
	}
	post(t, owner, "join", map[string]any{"into": api["id"], "from": web["id"]}, 200, "")
	if after := look(); after != before {
		t.Fatalf("join changed what the node sees:\n%s\n%s", before, after)
	}
}

func TestSplitLeavesNoActiveEntryWithoutRepo(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	a, _, _ := seedEntry(t, hub, ws, "demo-api", nil, nil)
	b, _, projB := seedEntry(t, hub, ws, "demo-web", nil, nil)
	post(t, owner, "join", map[string]any{"into": a, "from": b}, 200, "")
	deleteProject(t, owner, projB, map[string]any{"keep_history": true})
	post(t, owner, "split", map[string]any{"id": a, "key": "demo-web"}, 200, "")
	p := getPortfolio(t, owner, "")
	if e := entry(p, "projects", "demo-web"); e == nil || e["state"] != "dropped" || e["reason"] != "other" {
		t.Errorf("entry without a repo: %v", e)
	}
	if e := entry(p, "projects", "demo-api"); e == nil || e["state"] != "active" {
		t.Errorf("entry with a repo: %v", e)
	}
}

func deleteProject(t *testing.T, owner *Client, projID string, body map[string]any) {
	t.Helper()
	if body == nil {
		body = map[string]any{}
	}
	body["project_id"] = projID
	if st, b := owner.Do(http.MethodPost, "/api/cote/project/delete", body); st != 200 {
		t.Fatalf("delete project: %d %v", st, b)
	}
}

func rows(t *testing.T, hub *Hub) (n [4]int) {
	t.Helper()
	for i, col := range []string{"portfolio", "portfolio_sources", "portfolio_log", "work_days"} {
		n[i] = len(listRecs(t, hub, col, "id!=''"))
	}
	return
}

func TestDeleteErasesByDefault(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	for _, body := range []map[string]any{nil, {"keep_history": false}, {"keep_history": "yes"}} {
		ev := sendEvent(t, node, "demo-api", "status")
		deleteProject(t, owner, ev["project_id"].(string), body)
		if n := rows(t, hub); n != [4]int{} {
			t.Fatalf("%v left rows: %v", body, n)
		}
	}
}

func TestDeleteKeepsHistory(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	ev := sendEvent(t, node, "demo-api", "status")
	patch(t, hub, "projects", ev["project_id"].(string), map[string]any{"title": "Booking app"})
	deleteProject(t, owner, ev["project_id"].(string), map[string]any{"keep_history": true})
	_, _, done := seedEntry(t, hub, ws, "demo-done", map[string]any{"state": "done"}, nil)
	deleteProject(t, owner, done, map[string]any{"keep_history": true})

	p := getPortfolio(t, owner, "")
	e := entry(p, "projects", "Booking app")
	if e == nil || e["state"] != "dropped" || e["reason"] != "other" || e["work_days"] != 1.0 || e["workspace"] != "Acme" {
		t.Fatalf("kept entry %v", e)
	}
	if r := e["repos"].([]any)[0].(map[string]any); r["deleted"] != true {
		t.Errorf("repo %v", r)
	}
	if e = entry(p, "projects", "demo-done"); e == nil || e["state"] != "done" {
		t.Errorf("done entry %v", e)
	}
	if len(p["needs_answer"].([]any)) != 0 {
		t.Errorf("kept entries ask: %v", p["needs_answer"])
	}

	// A title that looks like a secret is not copied into the history.
	_, _, odd := seedEntry(t, hub, ws, "github.com/acme/demo-odd", nil, nil)
	patch(t, hub, "projects", odd, map[string]any{"title": "sk-" + strings.Repeat("a", 24)})
	deleteProject(t, owner, odd, map[string]any{"keep_history": true})
	if entry(getPortfolio(t, owner, ""), "projects", "demo-odd") == nil {
		t.Error("secret-shaped title was kept")
	}
}

func TestDeleteOneOfTwo(t *testing.T) {
	for _, keep := range []bool{true, false} {
		hub := startHub(t)
		owner := hub.NewUser(t)
		ws := newWorkspace(t, hub, "Acme")
		node, _ := hub.NewNode(t, ws)
		sendEvent(t, node, "demo-api", "status")
		web := sendEvent(t, node, "demo-web", "status")["project_id"].(string)
		_, a := source(t, hub, ws, "demo-api")
		_, b := source(t, hub, ws, "demo-web")
		post(t, owner, "join", map[string]any{"into": a["id"], "from": b["id"]}, 200, "")
		deleteProject(t, owner, web, map[string]any{"keep_history": keep})

		want := [4]int{1, 2, 3, 2}
		if !keep {
			want = [4]int{1, 1, 3, 1}
		}
		if n := rows(t, hub); n != want {
			t.Errorf("keep=%v: rows %v, want %v", keep, n, want)
		}
		if e := entry(getPortfolio(t, owner, ""), "projects", "demo-api"); e == nil || e["state"] != "active" || e["work_days"] != 1.0 {
			t.Errorf("keep=%v: entry %v", keep, e)
		}
	}
}

func TestDeleteWorkspaceHistory(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	del := func(ws, name string, keep bool) {
		t.Helper()
		if st, b := owner.Do(http.MethodPost, "/api/cote/workspace/delete", map[string]any{"workspace_id": ws, "confirm_name": name, "force": true, "keep_history": keep}); st != 200 {
			t.Fatalf("delete workspace: %d %v", st, b)
		}
	}
	acme, globex := newWorkspace(t, hub, "Old name"), newWorkspace(t, hub, "Globex")
	patch(t, hub, "workspaces", acme, map[string]any{"name": "Acme"})
	seedEntry(t, hub, acme, "demo-api", nil, nil)
	seedEntry(t, hub, globex, "demo-web", nil, nil)
	_, _, early := seedEntry(t, hub, globex, "demo-early", nil, nil)
	deleteProject(t, owner, early, map[string]any{"keep_history": true})

	del(acme, "Acme", true)
	if e := entry(getPortfolio(t, owner, ""), "projects", "demo-api"); e == nil || e["workspace"] != "Acme" || e["state"] != "dropped" {
		t.Errorf("kept %v", e)
	}
	del(globex, "Globex", false)
	if l := listRecs(t, hub, "portfolio", "id!=''"); len(l) != 1 || l[0]["workspace_id"] != acme {
		t.Errorf("after erasing Globex: %v", l)
	}
}

func TestReturningRepoIsCountedOnce(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	proj := sendEvent(t, node, "demo-api", "status")["project_id"].(string)
	deleteProject(t, owner, proj, map[string]any{"keep_history": true})
	_, item := source(t, hub, ws, "demo-api")
	patch(t, hub, "portfolio", item["id"].(string), map[string]any{"state_at": ago(days(2))})
	sendEvent(t, node, "demo-api", "status")

	p := getPortfolio(t, owner, "")
	if p["counts"].(map[string]any)["started"] != 1.0 || len(p["projects"].([]any)) != 1 {
		t.Fatalf("counted twice: %v", p["counts"])
	}
	if e := entry(p, "needs_answer", "demo-api"); e == nil || e["ask"] != "revive" {
		t.Errorf("no revive question: %v", p["needs_answer"])
	}
}

func TestEraseOnlyWithoutRepo(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	id, _, proj := seedEntry(t, hub, ws, "demo-api", nil, nil)
	post(t, owner, "erase", map[string]any{"id": id}, 409, "has_repo")
	post(t, owner, "erase", map[string]any{"id": "nope"}, 404, "not_found")
	if st, _ := node.Do(http.MethodPost, "/api/cote/portfolio/erase", map[string]any{"id": id}); st != 401 && st != 403 {
		t.Errorf("node reached erase: %d", st)
	}
	deleteProject(t, owner, proj, map[string]any{"keep_history": true})
	post(t, owner, "erase", map[string]any{"id": id}, 200, "")
	if n := rows(t, hub); n != [4]int{} {
		t.Errorf("left rows: %v", n)
	}
}

// Two joined repos, demo-api first. Returns the entry and both project ids.
func joinedPair(t *testing.T, hub *Hub, owner *Client, ws string) (item, api, web string) {
	t.Helper()
	item, _, api = seedEntry(t, hub, ws, "demo-api", nil, nil)
	from, _, web := seedEntry(t, hub, ws, "demo-web", nil, nil)
	post(t, owner, "join", map[string]any{"into": item, "from": from}, 200, "")
	return
}

func TestEraseLeavesKeptSibling(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	item, api, web := joinedPair(t, hub, owner, ws)
	deleteProject(t, owner, web, map[string]any{"keep_history": true})
	deleteProject(t, owner, api, nil)
	p := getPortfolio(t, owner, "")
	e := entry(p, "projects", "demo-web")
	if e == nil || e["id"] != item || e["state"] != "dropped" || len(e["repos"].([]any)) != 1 {
		t.Fatalf("the history kept for demo-web is gone or wrong: %v", p["projects"])
	}
}

func TestTitleLeavesWithItsRepo(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	item, api, _ := joinedPair(t, hub, owner, ws)
	own := post(t, owner, "split", map[string]any{"id": item, "key": "demo-api"}, 200, "")["id"]
	p := getPortfolio(t, owner, "")
	if a, w := entry(p, "projects", "demo-api"), entry(p, "projects", "demo-web"); a == nil || w == nil || a["id"] != own || w["id"] != item {
		t.Fatalf("titles after split: %v", p["projects"])
	}
	post(t, owner, "join", map[string]any{"into": own, "from": item}, 200, "")
	deleteProject(t, owner, api, nil)
	if p = getPortfolio(t, owner, ""); entry(p, "projects", "demo-web") == nil || entry(p, "projects", "demo-api") != nil {
		t.Fatalf("title of the erased repo stayed: %v", p["projects"])
	}
}

func TestProposalLeavesWithItsRepo(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	item, _, web := joinedPair(t, hub, owner, ws)
	propose := map[string]any{"project_key": "demo-web", "state": "done", "note": "Web is done"}
	post(t, node, "propose", propose, 200, "")
	own := post(t, owner, "split", map[string]any{"id": item, "key": "demo-web"}, 200, "")["id"]
	p := getPortfolio(t, owner, "")
	if a, w := entry(p, "projects", "demo-api"), entry(p, "projects", "demo-web"); a["proposal"] != nil || w["proposal"] == nil {
		t.Fatalf("after split: api %v, web %v", a["proposal"], w["proposal"])
	}
	post(t, owner, "join", map[string]any{"into": item, "from": own}, 200, "")
	for _, keep := range []bool{true, false} {
		post(t, node, "propose", propose, 200, "")
		deleteProject(t, owner, web, map[string]any{"keep_history": keep})
		if _, it := source(t, hub, ws, "demo-api"); it["proposal"] != nil {
			t.Errorf("keep=%v: proposal of the deleted repo stayed: %v", keep, it["proposal"])
		}
		web = sendEvent(t, node, "demo-web", "status")["project_id"].(string)
	}
}

func TestJoinDoesNotCopySecretTitle(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := newWorkspace(t, hub, "Acme")
	a, _, proj := seedEntry(t, hub, ws, "demo-api", nil, nil)
	b, _, _ := seedEntry(t, hub, ws, "demo-web", nil, nil)
	patch(t, hub, "projects", proj, map[string]any{"title": "sk-" + strings.Repeat("a", 24)})
	post(t, owner, "join", map[string]any{"into": a, "from": b}, 200, "")
	if _, it := source(t, hub, ws, "demo-api"); it["title"] != "" {
		t.Errorf("stored title %v", it["title"])
	}
}

// The owner may also delete records through the collection API, which skips our delete routes.
func TestDirectDeleteErasesHistory(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	acme, globex := newWorkspace(t, hub, "Acme"), newWorkspace(t, hub, "Globex")
	_, _, proj := seedEntry(t, hub, acme, "demo-api", nil, nil)
	_, _, kept := seedEntry(t, hub, globex, "demo-web", nil, nil)
	deleteProject(t, owner, kept, map[string]any{"keep_history": true})
	for _, path := range []string{"projects/records/" + proj, "workspaces/records/" + globex} {
		if st, b := owner.Do(http.MethodDelete, "/api/collections/"+path, nil); st != 204 {
			t.Fatalf("delete %s: %d %v", path, st, b)
		}
	}
	if n := rows(t, hub); n != [4]int{} {
		t.Errorf("left rows: %v", n)
	}
}

// Monitoring comes first: a broken history table must not stop events, questions or new projects.
func TestHistoryFailureDoesNotBlockEvents(t *testing.T) {
	// Dropping a collection makes PocketBase write a migration file, so give this hub its own folder.
	mig := filepath.Join(t.TempDir(), "migrations")
	if err := os.CopyFS(mig, os.DirFS(filepath.Join("..", "pb_migrations"))); err != nil {
		t.Fatal(err)
	}
	hub := startHubAt(t, t.TempDir(), mig, filepath.Join("..", "pb_hooks"), nil)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	sendEvent(t, node, "demo-api", "session.start")
	for _, col := range []string{"work_days", "portfolio_log"} {
		if st, b := hub.Super.Do(http.MethodDelete, "/api/collections/"+col, nil); st != 204 {
			t.Fatalf("drop %s: %d %v", col, st, b)
		}
	}
	sendEvent(t, node, "demo-api", "question")
	if r := listRecs(t, hub, "requests", "status='open'"); len(r) != 1 {
		t.Errorf("want the question to reach the owner, got %d requests", len(r))
	}
	sendEvent(t, node, "demo-web", "status")
}

func TestMissingEntryIsCreatedOnWork(t *testing.T) {
	hub := startHub(t)
	ws := newWorkspace(t, hub, "Acme")
	node, _ := hub.NewNode(t, ws)
	sendEvent(t, node, "demo-api", "session.start")
	_, item := source(t, hub, ws, "demo-api")
	if st, b := hub.Super.Do(http.MethodDelete, "/api/collections/portfolio/records/"+item["id"].(string), nil); st != 204 {
		t.Fatalf("delete entry: %d %v", st, b)
	}
	sendEvent(t, node, "demo-api", "status")
	source(t, hub, ws, "demo-api")
	if n := rows(t, hub); n != [4]int{1, 1, 1, 1} {
		t.Errorf("rows %v", n)
	}
}
