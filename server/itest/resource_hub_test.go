package itest

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestResourceHubCollectionsAreOwnerOnly(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, owner, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 15,
	})
	node, nodeID := hub.NewNode(t, wsID)

	resID := mustCreate(t, hub.Super, "resources", map[string]any{"key": "demo-key-1", "kind": "hardware", "name": "workstation-a"})
	_, bare := hub.Super.Do(http.MethodGet, "/api/collections/resources/records/"+resID, nil)
	// PocketBase select fields have no default; task 3 must set hub_approval="inherit" explicitly.
	if bare["hub_approval"] != "" {
		t.Fatalf("unexpected hub_approval default: %v", bare["hub_approval"])
	}
	mustCreate(t, hub.Super, "resource_access", map[string]any{"resource": resID, "node": nodeID})
	mustCreate(t, hub.Super, "machine_policy", map[string]any{"installation": "0123456789abcdef0123456789abcdef"})

	for _, c := range []string{"resources", "resource_access", "machine_policy", "hub_policy"} {
		st, body := node.Do(http.MethodGet, "/api/collections/"+c+"/records", nil)
		// PocketBase answers a failed list rule with 200 and no items.
		if st == http.StatusOK {
			if items, _ := body["items"].([]any); len(items) != 0 {
				t.Fatalf("node list %s leaked records: %v", c, body)
			}
		} else if st != http.StatusForbidden && st != http.StatusNotFound {
			t.Fatalf("node list %s: want 403/404 or empty 200, got %d %v", c, st, body)
		}
		st, body = owner.Do(http.MethodGet, "/api/collections/"+c+"/records", nil)
		if st != http.StatusOK {
			t.Fatalf("owner list %s: want 200, got %d %v", c, st, body)
		}
		if items, _ := body["items"].([]any); len(items) < 1 {
			t.Fatalf("owner sees no %s records: %v", c, body)
		}
		if c == "hub_policy" {
			items, _ := body["items"].([]any)
			if len(items) != 1 {
				t.Fatalf("hub_policy: want 1 seeded record, got %v", body)
			}
			rec, _ := items[0].(map[string]any)
			if rec["default_mode"] != "manual" || rec["paused"] != false {
				t.Fatalf("hub_policy seed wrong: %v", rec)
			}
		}
	}

	const install = "0123456789abcdef0123456789abcdef"
	st, body := node.DoWithHeaders(http.MethodGet, "/api/cote/me", nil, map[string]string{"X-Cote-Install": install})
	if st != http.StatusOK {
		t.Fatalf("me failed: %d %v", st, body)
	}
	_, rec := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	if rec["installation"] != install {
		t.Fatalf("installation not stored: %v", rec["installation"])
	}

	// invalid values are ignored
	node.DoWithHeaders(http.MethodGet, "/api/cote/me", nil, map[string]string{"X-Cote-Install": "ABCDEF0123456789abcdef0123456789"})
	_, rec = hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	if rec["installation"] != install {
		t.Fatalf("invalid installation overwrote value: %v", rec["installation"])
	}
}

const (
	instA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	instB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
)

func report(n *Client, inst string, body map[string]any) (int, map[string]any) {
	h := map[string]string{}
	if inst != "" {
		h["X-Cote-Install"] = inst
	}
	return n.DoWithHeaders(http.MethodPost, "/api/cote/resources/report", body, h)
}

func listRecs(t *testing.T, hub *Hub, coll, filter string) []map[string]any {
	t.Helper()
	st, body := hub.Super.Do(http.MethodGet, "/api/collections/"+coll+"/records?perPage=200&filter="+url.QueryEscape(filter), nil)
	if st != http.StatusOK {
		t.Fatalf("list %s: %d %v", coll, st, body)
	}
	var out []map[string]any
	for _, it := range body["items"].([]any) {
		out = append(out, it.(map[string]any))
	}
	return out
}

func oneRes(t *testing.T, hub *Hub, key string) map[string]any {
	t.Helper()
	r := listRecs(t, hub, "resources", "key='"+key+"'")
	if len(r) != 1 {
		t.Fatalf("want 1 resource %s, got %d", key, len(r))
	}
	return r[0]
}

func accessCount(t *testing.T, hub *Hub, resID string) int {
	return len(listRecs(t, hub, "resource_access", "resource='"+resID+"'"))
}

func hwModelReport() map[string]any {
	return map[string]any{
		"hardware":     map[string]any{"os": "darwin", "cpus": 8, "ram_gb": 32},
		"local_models": []any{map[string]any{"runtime": "ollama", "name": "demo-model", "loaded": true}},
	}
}

func TestReportUpsertsOneHardwarePerInstallation(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws1 := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	ws2 := mustCreate(t, owner, "workspaces", map[string]any{"name": "Globex", "status_interval_min": 15})
	for _, ws := range []string{ws1, ws1, ws2} {
		n, _ := hub.NewNode(t, ws)
		if st, b := report(n, instA, hwModelReport()); st != 200 {
			t.Fatalf("report: %d %v", st, b)
		}
	}
	hw := oneRes(t, hub, "machine:"+instA+"/hardware")
	m := oneRes(t, hub, "machine:"+instA+"/model:ollama:demo-model")
	for _, r := range []map[string]any{hw, m} {
		if n := accessCount(t, hub, r["id"].(string)); n != 3 {
			t.Fatalf("want 3 access rows, got %d", n)
		}
		if r["hub_approval"] != "inherit" || r["archived"] != false || r["first_seen"] == "" || r["refresh_interval_min"] != float64(60) {
			t.Fatalf("defaults not set: %v", r)
		}
	}
	if m["status"] != "in_use" || m["scope"] != "machine" || m["installation"] != instA {
		t.Fatalf("model fields: %v", m)
	}
	if len(listRecs(t, hub, "resources", "key~'machine:'")) != 2 {
		t.Fatalf("expected exactly 2 machine resources")
	}
}

func TestSameHostnameDifferentInstallationsStaySeparate(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	for _, inst := range []string{instA, instB} {
		n, id := hub.NewNode(t, ws)
		hub.Super.Do(http.MethodPatch, "/api/collections/nodes/records/"+id, map[string]any{"machine": "workstation-a"})
		report(n, inst, hwModelReport())
	}
	a := oneRes(t, hub, "machine:"+instA+"/hardware")
	b := oneRes(t, hub, "machine:"+instB+"/hardware")
	if accessCount(t, hub, a["id"].(string)) != 1 || accessCount(t, hub, b["id"].(string)) != 1 {
		t.Fatalf("access crossed between installations")
	}
}

func TestReportWithoutInstallationUsesNodePrefix(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, id := hub.NewNode(t, ws)
	if st, b := report(n, "", hwModelReport()); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	r := oneRes(t, hub, "node:"+id+"/hardware")
	if r["scope"] != "node" || r["installation"] != "" {
		t.Fatalf("scope: %v", r)
	}
}

func TestOwnerValueSurvivesReportWithoutField(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, id := hub.NewNode(t, ws)
	q := func(extra map[string]any) map[string]any {
		e := map[string]any{"harness": "claude-code", "plan": "Max"}
		for k, v := range extra {
			e[k] = v
		}
		return map[string]any{"quotas": []any{e}}
	}
	if st, b := report(n, instA, q(nil)); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	key := "node:" + id + "/plan:claude-code"
	r := oneRes(t, hub, key)
	if r["kind"] != "plan" || r["status"] != "unknown" || r["remaining_known"] != false {
		t.Fatalf("initial: %v", r)
	}
	if st, b := hub.Super.Do(http.MethodPatch, "/api/collections/resources/records/"+r["id"].(string), map[string]any{
		"remaining_pct": 40, "remaining_known": true, "value_source": "owner",
		"value_updated_at": time.Now().UTC().Format("2006-01-02 15:04:05.000Z"),
	}); st != 200 {
		t.Fatalf("owner set: %d %v", st, b)
	}
	report(n, instA, q(nil))
	r = oneRes(t, hub, key)
	if r["remaining_pct"] != float64(40) || r["value_source"] != "owner" || r["remaining_known"] != true {
		t.Fatalf("owner value lost: %v", r)
	}
	// A report without quotas, and one with a far-future updated_at and no value, must not touch it.
	report(n, instA, hwModelReport())
	report(n, instA, q(map[string]any{"updated_at": "2099-01-01T00:00:00Z"}))
	report(n, instA, q(map[string]any{"updated_at": "garbage"}))
	r = oneRes(t, hub, key)
	if r["remaining_pct"] != float64(40) || r["value_source"] != "owner" || r["remaining_known"] != true {
		t.Fatalf("owner value clobbered: %v", r)
	}
	if v, _ := r["value_updated_at"].(string); v >= "2099" {
		t.Fatalf("value_updated_at moved to the future: %v", v)
	}
	report(n, instA, q(map[string]any{"remaining_pct": 0, "updated_at": "2001-01-01T00:00:00Z"}))
	r = oneRes(t, hub, key)
	if r["status"] != "exhausted" || r["remaining_known"] != true || r["value_source"] != "reported" || r["remaining_pct"] != float64(0) {
		t.Fatalf("report did not apply: %v", r)
	}
}

func TestDroppedModelRemovesOnlyThatNodesAccess(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n1, _ := hub.NewNode(t, ws)
	n2, _ := hub.NewNode(t, ws)
	report(n1, instA, hwModelReport())
	report(n2, instA, hwModelReport())
	m := oneRes(t, hub, "machine:"+instA+"/model:ollama:demo-model")
	// n1 now reports a full local_models list without the model.
	st, b := report(n1, instA, map[string]any{"local_models": []any{map[string]any{"runtime": "ollama", "name": "demo-other"}}})
	if st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	if n := accessCount(t, hub, m["id"].(string)); n != 1 {
		t.Fatalf("want 1 remaining access row, got %d", n)
	}
	oneRes(t, hub, "machine:"+instA+"/model:ollama:demo-model")
	oneRes(t, hub, "machine:"+instA+"/model:ollama:demo-other")
}

func TestUnfingerprintedPlansStayPerNode(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	for i := 0; i < 2; i++ {
		n, _ := hub.NewNode(t, ws)
		report(n, instA, map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Max"}}})
	}
	if got := len(listRecs(t, hub, "resources", "kind='plan'")); got != 2 {
		t.Fatalf("want 2 plan resources, got %d", got)
	}
	// With a fingerprint they share one account resource.
	for i := 0; i < 2; i++ {
		n, _ := hub.NewNode(t, ws)
		report(n, instA, map[string]any{"quotas": []any{map[string]any{"harness": "codex", "account_fingerprint": "0123456789abcdef"}}})
	}
	r := oneRes(t, hub, "account:codex:0123456789abcdef")
	if accessCount(t, hub, r["id"].(string)) != 2 || r["scope"] != "account" {
		t.Fatalf("fingerprinted plan: %v", r)
	}
}

func TestMachinePolicyRecorded(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, _ := hub.NewNode(t, ws)
	body := hwModelReport()
	body["machine_policy"] = map[string]any{"collab_ceiling": "info", "remote_collab_change": "confirm", "auto_allowed": []any{}, "require_signed": true}
	if st, b := report(n, instA, body); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	p := listRecs(t, hub, "machine_policy", "installation='"+instA+"'")
	if len(p) != 1 || p[0]["collab_ceiling"] != "info" || p[0]["require_signed"] != true || p[0]["remote_collab_change"] != "confirm" {
		t.Fatalf("policy: %v", p)
	}

	// `cote collab/mode/trust` send the policy alone: it updates, and inventory is left as it was.
	before := listRecs(t, hub, "node_resources", "id!=''")
	nRes := len(listRecs(t, hub, "resources", "id!=''"))
	policyOnly := map[string]any{"machine_policy": map[string]any{"collab_ceiling": "act", "remote_collab_change": "confirm", "auto_allowed": []any{}}}
	if st, b := report(n, instA, policyOnly); st != 200 {
		t.Fatalf("policy-only report: %d %v", st, b)
	}
	after := listRecs(t, hub, "node_resources", "id!=''")
	p = listRecs(t, hub, "machine_policy", "installation='"+instA+"'")
	if p[0]["collab_ceiling"] != "act" || len(after) != 1 || after[0]["reported_at"] != before[0]["reported_at"] ||
		len(listRecs(t, hub, "resources", "id!=''")) != nRes {
		t.Fatalf("policy-only report changed inventory: policy=%v before=%v after=%v", p, before, after)
	}
}

func TestReportSecretInMachinePolicyRejected(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, _ := hub.NewNode(t, ws)
	body := hwModelReport()
	body["machine_policy"] = map[string]any{"collab_ceiling": "info", "remote_collab_change": "confirm", "auto_allowed": []any{"sk-abcdefgh"}}
	st, b := report(n, instA, body)
	if st != 400 || b["error"] != "secret_rejected" {
		t.Fatalf("want 400 secret_rejected, got %d %v", st, b)
	}
	if len(listRecs(t, hub, "resources", "id!=''")) != 0 || len(listRecs(t, hub, "machine_policy", "id!=''")) != 0 {
		t.Fatalf("partial writes after rejection")
	}
}

func TestAccessIsPerSectionPresentInReport(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n1, _ := hub.NewNode(t, ws)
	n2, _ := hub.NewNode(t, ws)
	full := hwModelReport()
	full["quotas"] = []any{map[string]any{"harness": "claude-code", "plan": "Max"}}
	report(n1, instA, full)
	report(n2, instA, hwModelReport())
	hw := oneRes(t, hub, "machine:"+instA+"/hardware")
	rows := listRecs(t, hub, "resource_access", "resource='"+hw["id"].(string)+"'")
	before := map[string]string{}
	for _, r := range rows {
		before[r["id"].(string)] = r["last_reported"].(string)
	}
	time.Sleep(20 * time.Millisecond)
	// Quota-only report: hardware and model access untouched.
	report(n1, instA, map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Max"}}})
	rows = listRecs(t, hub, "resource_access", "resource='"+hw["id"].(string)+"'")
	if len(rows) != 2 {
		t.Fatalf("hardware access removed: %d", len(rows))
	}
	for _, r := range rows {
		if before[r["id"].(string)] != r["last_reported"] {
			t.Fatalf("hardware access refreshed by quota-only report")
		}
	}
	// Empty models list removes only this node's model row.
	report(n1, instA, map[string]any{"local_models": []any{}})
	m := oneRes(t, hub, "machine:"+instA+"/model:ollama:demo-model")
	if n := accessCount(t, hub, m["id"].(string)); n != 1 {
		t.Fatalf("want 1 model access row left, got %d", n)
	}
	if n := accessCount(t, hub, hw["id"].(string)); n != 2 {
		t.Fatalf("hardware access changed: %d", n)
	}
}

func TestQuotasAndCreditsAreAdditive(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n1, id1 := hub.NewNode(t, ws)
	n2, id2 := hub.NewNode(t, ws)
	q := func(h string) map[string]any {
		return map[string]any{"harness": h, "plan": "Max", "account_fingerprint": "0123456789abcdef"}
	}
	c := func(n string) map[string]any {
		return map[string]any{"category": "credit", "name": n, "credits": "5 CU", "account_fingerprint": "fedcba9876543210"}
	}
	for _, n := range []*Client{n1, n2} {
		report(n, instA, map[string]any{"quotas": []any{q("claude-code"), q("codex")}, "session_items": []any{c("Demo Colab"), c("Demo Kaggle")}})
	}
	pb := oneRes(t, hub, "account:codex:0123456789abcdef")
	cb := oneRes(t, hub, "account:demo kaggle:fedcba9876543210")
	rowsOf := func(id string) map[string]string {
		m := map[string]string{}
		for _, r := range listRecs(t, hub, "resource_access", "resource='"+id+"'") {
			m[r["node"].(string)] = r["last_reported"].(string)
		}
		return m
	}
	pBefore, cBefore := rowsOf(pb["id"].(string)), rowsOf(cb["id"].(string))
	time.Sleep(20 * time.Millisecond)
	report(n1, instA, map[string]any{"quotas": []any{q("claude-code")}, "session_items": []any{c("Demo Colab")}})
	for id, before := range map[string]map[string]string{pb["id"].(string): pBefore, cb["id"].(string): cBefore} {
		after := rowsOf(id)
		for node, ts := range before {
			if after[node] != ts {
				t.Fatalf("access for unlisted item changed (%s): %v -> %v", id, before, after)
			}
		}
	}
	// Explicit removal drops only this node's credit row.
	report(n1, instA, map[string]any{"remove_session_item": map[string]any{"category": "credit", "name": "Demo Kaggle"}})
	got := rowsOf(cb["id"].(string))
	if _, has1 := got[id1]; has1 || len(got) != 1 {
		t.Fatalf("want only node2's row left, got %v (n1=%s n2=%s)", got, id1, id2)
	}
	if _, has2 := got[id2]; !has2 {
		t.Fatalf("node2 row missing: %v", got)
	}
}

func getRes(t *testing.T, c *Client, query string) map[string]any {
	t.Helper()
	st, body := c.Do(http.MethodGet, "/api/cote/resources"+query, nil)
	if st != http.StatusOK {
		t.Fatalf("GET resources%s: %d %v", query, st, body)
	}
	return body
}

func machineByInst(t *testing.T, res map[string]any, inst string) map[string]any {
	t.Helper()
	for _, m := range res["machines"].([]any) {
		if mm := m.(map[string]any); mm["installation"] == inst {
			return mm
		}
	}
	t.Fatalf("no machine group %s in %v", inst, res["machines"])
	return nil
}

func itemByKey(items []any, key string) map[string]any {
	for _, it := range items {
		if m := it.(map[string]any); m["key"] == key {
			return m
		}
	}
	return nil
}

func TestResourcesGetGroupsAndFilters(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	for _, h := range []string{"claude-code", "codex", "antigravity"} {
		n, id := hub.NewNode(t, ws)
		if st, b := hub.Super.Do(http.MethodPatch, "/api/collections/nodes/records/"+id, map[string]any{"harness": h}); st != 200 {
			t.Fatalf("patch harness: %d %v", st, b)
		}
		if st, b := report(n, instA, hwModelReport()); st != 200 {
			t.Fatalf("report: %d %v", st, b)
		}
	}
	nb, _ := hub.NewNode(t, ws)
	if st, b := report(nb, instB, map[string]any{
		"local_models": []any{map[string]any{"runtime": "ollama", "name": "other-model"}},
		"hardware":     map[string]any{"gpus": []any{map[string]any{"name": "demo-gpu"}}},
	}); st != 200 {
		t.Fatalf("report B: %d %v", st, b)
	}

	res := getRes(t, owner, "")
	if len(res["machines"].([]any)) != 2 {
		t.Fatalf("want 2 machine groups: %v", res["machines"])
	}
	a := machineByInst(t, res, instA)
	if len(a["harnesses"].([]any)) != 3 || len(a["workspaces"].([]any)) != 1 {
		t.Fatalf("group A harnesses/workspaces: %v", a)
	}
	sum := res["summary"].(map[string]any)
	if sum["machines_reporting"] != float64(2) || sum["local_models"] != float64(2) || sum["gpus"] != float64(1) || sum["in_use"] != float64(1) {
		t.Fatalf("summary: %v", sum)
	}

	res = getRes(t, owner, "?kind=local_model&q=demo")
	ms := res["machines"].([]any)
	if len(ms) != 1 {
		t.Fatalf("filtered groups: %v", ms)
	}
	items := ms[0].(map[string]any)["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["name"] != "demo-model" {
		t.Fatalf("filtered items: %v", items)
	}
	sum = res["summary"].(map[string]any)
	if sum["machines_reporting"] != float64(1) || sum["local_models"] != float64(1) || sum["gpus"] != float64(0) {
		t.Fatalf("filtered summary: %v", sum)
	}
	if got := getRes(t, owner, "?harness=codex")["machines"].([]any); len(got) != 1 {
		t.Fatalf("harness filter: %v", got)
	}
	if got := getRes(t, owner, "?machine="+instB)["machines"].([]any); len(got) != 1 {
		t.Fatalf("machine filter: %v", got)
	}

	for _, p := range []struct{ m, path string }{{"GET", ""}, {"POST", "/edit"}, {"POST", "/merge"}} {
		if st, _ := nb.Do(p.m, "/api/cote/resources"+p.path, map[string]any{}); st != 401 && st != 403 {
			t.Fatalf("node %s %s: want 401/403, got %d", p.m, p.path, st)
		}
	}
}

func startSession(t *testing.T, hub *Hub, nodeID, projID, hsid, state string) {
	t.Helper()
	mustCreate(t, hub.Super, "sessions", map[string]any{"node": nodeID, "project": projID, "harness_session_id": hsid, "state": state})
}

func TestResourcesGetSessionsAreLiveOnly(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	proj := mustCreate(t, hub.Super, "projects", map[string]any{"workspace": ws, "key": "github.com/acme/demo-res", "title": "Demo Res", "env": "dev"})
	n, nodeID := hub.NewNode(t, ws)
	if st, b := report(n, instA, hwModelReport()); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	startSession(t, hub, nodeID, proj, "live-1", "working")
	startSession(t, hub, nodeID, proj, "gone-1", "ended")

	item := itemByKey(machineByInst(t, getRes(t, owner, ""), instA)["items"].([]any), "machine:"+instA+"/hardware")
	ss := item["sessions"].([]any)
	if len(ss) != 1 {
		t.Fatalf("want 1 live session, got %v", ss)
	}
	s := ss[0].(map[string]any)
	if s["state"] != "working" || s["project_title"] != "Demo Res" || s["workspace_name"] != "Acme" || s["harness"] != "claude-code" || s["session_id"] == "" {
		t.Fatalf("session fields: %v", s)
	}
}

func TestEditOwnerValueAndClear(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, _ := hub.NewNode(t, ws)
	if st, b := report(n, "", map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Pro", "remaining_pct": 70}}}); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	recs := listRecs(t, hub, "resources", "kind='plan'")
	id := recs[0]["id"].(string)
	edit := func(b map[string]any) (int, map[string]any) {
		b["id"] = id
		return owner.Do(http.MethodPost, "/api/cote/resources/edit", b)
	}
	// A label-only edit must not restamp the value as an owner value.
	before := listRecs(t, hub, "resources", "id='"+id+"'")[0]
	if st, _ := edit(map[string]any{"label": "Acme Pro 2"}); st != 200 {
		t.Fatalf("label-only edit failed")
	}
	after := listRecs(t, hub, "resources", "id='"+id+"'")[0]
	if after["label"] != "Acme Pro 2" || after["value_updated_at"] != before["value_updated_at"] || after["value_source"] != before["value_source"] || after["value_updated_by"] != before["value_updated_by"] {
		t.Fatalf("label-only edit changed value metadata: %v -> %v", before, after)
	}
	if after["value_source"] != "reported" {
		t.Fatalf("reported value should stay reported: %v", after)
	}
	if st, b := edit(map[string]any{"label": "Acme Pro", "limit_text": "5h window", "remaining_pct": 25, "credits": "12 CU", "reset_at": "2026-12-20T10:00:00Z"}); st != 200 {
		t.Fatalf("edit: %d %v", st, b)
	}
	r := listRecs(t, hub, "resources", "id='"+id+"'")[0]
	if r["label"] != "Acme Pro" || r["remaining_pct"] != float64(25) || r["remaining_known"] != true || r["value_source"] != "owner" ||
		r["value_updated_by"] != "owner" || r["value_updated_at"] == "" || r["limit_text"] != "5h window" || r["credits"] != "12 CU" || r["status"] != "available" {
		t.Fatalf("after edit: %v", r)
	}
	if st, _ := edit(map[string]any{"remaining_pct": nil}); st != 200 {
		t.Fatalf("clear failed")
	}
	r = listRecs(t, hub, "resources", "id='"+id+"'")[0]
	if r["remaining_known"] != false || r["status"] != "unknown" {
		t.Fatalf("after clear: %v", r)
	}
	if st, _ := edit(map[string]any{"remaining_pct": 0}); st != 200 {
		t.Fatalf("zero failed")
	}
	if r = listRecs(t, hub, "resources", "id='"+id+"'")[0]; r["status"] != "exhausted" || r["remaining_known"] != true {
		t.Fatalf("after zero: %v", r)
	}
	// Rejections leave the record untouched.
	if st, b := edit(map[string]any{"label": "hf_secretvalue123456789"}); st != 400 || b["error"] != "secret_rejected" {
		t.Fatalf("secret: %d %v", st, b)
	}
	for _, bad := range []any{101, -1, "50"} {
		if st, b := edit(map[string]any{"remaining_pct": bad}); st != 400 {
			t.Fatalf("remaining_pct %v: %d %v", bad, st, b)
		}
	}
	if st, _ := edit(map[string]any{"label": strings.Repeat("a", 4001)}); st != 400 {
		t.Fatalf("oversize label accepted")
	}
	if st, _ := owner.Do(http.MethodPost, "/api/cote/resources/edit", map[string]any{"id": "nope", "label": "x"}); st != 404 {
		t.Fatalf("missing id: %d", st)
	}
	if r = listRecs(t, hub, "resources", "id='"+id+"'")[0]; r["label"] != "Acme Pro" {
		t.Fatalf("rejected edit changed label: %v", r["label"])
	}
}

func TestMergeIsDisplayOnly(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	proj := mustCreate(t, hub.Super, "projects", map[string]any{"workspace": ws, "key": "github.com/acme/demo-merge", "title": "Demo Merge", "env": "dev"})
	n1, node1 := hub.NewNode(t, ws)
	n2, node2 := hub.NewNode(t, ws)
	// No verifiable account id: one separate plan row per node.
	if st, b := report(n1, "", map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Pro", "remaining_pct": 70}}}); st != 200 {
		t.Fatalf("report1: %d %v", st, b)
	}
	if st, b := report(n2, "", map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Pro", "remaining_pct": 40}}}); st != 200 {
		t.Fatalf("report2: %d %v", st, b)
	}
	startSession(t, hub, node1, proj, "m-1", "working")
	startSession(t, hub, node2, proj, "m-2", "idle")
	a := oneRes(t, hub, "node:"+node1+"/plan:claude-code")
	b := oneRes(t, hub, "node:"+node2+"/plan:claude-code")
	aID, bID := a["id"].(string), b["id"].(string)
	accessBefore := len(listRecs(t, hub, "resource_access", "resource='"+aID+"'"))

	planCount := func() (int, map[string]any) {
		res := getRes(t, owner, "?kind=plan")
		n := 0
		var row map[string]any
		for _, m := range res["machines"].([]any) {
			for range m.(map[string]any)["items"].([]any) {
				t.Fatalf("plan rows must be in accounts, not machine groups: %v", m)
			}
		}
		for _, it := range res["accounts"].([]any) {
			n++
			row = it.(map[string]any)
		}
		return n, row
	}
	if n, _ := planCount(); n != 2 {
		t.Fatalf("want 2 plan rows before merge, got %d", n)
	}
	merge := func(from, into string) (int, map[string]any) {
		return owner.Do(http.MethodPost, "/api/cote/resources/merge", map[string]any{"from": from, "into": into})
	}
	if st, r := merge(aID, bID); st != 200 {
		t.Fatalf("merge: %d %v", st, r)
	}
	n, row := planCount()
	if n != 1 || row["id"] != bID || len(row["sessions"].([]any)) != 2 {
		t.Fatalf("after merge want one row with 2 sessions, got n=%d %v", n, row)
	}
	if got := len(listRecs(t, hub, "resource_access", "resource='"+aID+"'")); got != accessBefore {
		t.Fatalf("merge changed resource_access: %d -> %d", accessBefore, got)
	}
	if st, r := merge(aID, aID); st != 400 {
		t.Fatalf("self merge: %d %v", st, r)
	}
	if st, r := merge(bID, aID); st != 400 || r["error"] != "merge_cycle" {
		t.Fatalf("cycle: %d %v", st, r)
	}
	if st, r := merge(aID, ""); st != 200 {
		t.Fatalf("undo: %d %v", st, r)
	}
	if n, _ := planCount(); n != 2 {
		t.Fatalf("want 2 rows after undo, got %d", n)
	}
	hw := mustCreate(t, hub.Super, "resources", map[string]any{"key": "demo-hw", "kind": "hardware", "scope": "machine", "name": "workstation-a"})
	if st, r := merge(aID, hw); st != 400 || r["error"] != "merge_kind_mismatch" {
		t.Fatalf("kind mismatch: %d %v", st, r)
	}
	m1 := mustCreate(t, hub.Super, "resources", map[string]any{"key": "demo-m1", "kind": "local_model", "scope": "machine", "name": "m1"})
	m2 := mustCreate(t, hub.Super, "resources", map[string]any{"key": "demo-m2", "kind": "local_model", "scope": "machine", "name": "m2"})
	if st, r := merge(m1, m2); st != 400 || r["error"] != "merge_kind_mismatch" {
		t.Fatalf("machine-scope merge: %d %v", st, r)
	}
}

func TestArchiveAfter30Days(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{"COTE_TEST": "1"})
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, _ := hub.NewNode(t, ws)
	if st, b := report(n, instA, hwModelReport()); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	old := oneRes(t, hub, "machine:"+instA+"/model:ollama:demo-model")
	hub.Super.Do(http.MethodPatch, "/api/collections/resources/records/"+old["id"].(string), map[string]any{
		"last_seen": time.Now().UTC().Add(-31 * 24 * time.Hour).Format("2006-01-02 15:04:05.000Z"),
	})
	if st, b := hub.Anon.Do(http.MethodPost, "/api/cote/test/run-cron", nil); st != 200 {
		t.Fatalf("cron: %d %v", st, b)
	}
	if r := oneRes(t, hub, "machine:"+instA+"/model:ollama:demo-model"); r["archived"] != true {
		t.Fatalf("old resource not archived: %v", r)
	}
	if r := oneRes(t, hub, "machine:"+instA+"/hardware"); r["archived"] != false {
		t.Fatalf("fresh resource archived: %v", r)
	}
	key := "machine:" + instA + "/model:ollama:demo-model"
	items := machineByInst(t, getRes(t, owner, ""), instA)["items"].([]any)
	if itemByKey(items, key) != nil {
		t.Fatalf("archived item shown without gone=1")
	}
	items = machineByInst(t, getRes(t, owner, "?gone=1"), instA)["items"].([]any)
	if itemByKey(items, key) == nil {
		t.Fatalf("archived item missing with gone=1")
	}
}

func TestSecurityOverviewOwnerOnly(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, nodeID := hub.NewNode(t, ws)
	body := hwModelReport()
	body["machine_policy"] = map[string]any{"collab_ceiling": "info", "remote_collab_change": "confirm", "auto_allowed": []any{}, "require_signed": true}
	if st, b := report(n, instA, body); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	mustCreate(t, owner, "projects", map[string]any{"workspace": ws, "key": "demo-a", "title": "demo-a", "env": "dev", "sensitivity": "isolated"})

	if st, _ := n.Do(http.MethodGet, "/api/cote/security/overview", nil); st != http.StatusUnauthorized && st != http.StatusForbidden {
		t.Fatalf("node must be denied, got %d", st)
	}
	st, res := owner.Do(http.MethodGet, "/api/cote/security/overview", nil)
	if st != http.StatusOK {
		t.Fatalf("owner: %d %v", st, res)
	}
	hubInfo := res["hub"].(map[string]any)
	if hubInfo["signing"].(map[string]any)["enabled"] != false {
		t.Fatalf("signing should be off: %v", hubInfo)
	}
	_, ul := hub.Super.Do(http.MethodGet, "/api/collections/users/records?perPage=1", nil)
	ownerID := ul["items"].([]any)[0].(map[string]any)["id"].(string)
	mustCreate(t, hub.Super, "signing_keys", map[string]any{
		"user": ownerID, "public_key": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "key_id": "0123456789ABCDEF",
	})
	_, res = owner.Do(http.MethodGet, "/api/cote/security/overview", nil)
	if sg := res["hub"].(map[string]any)["signing"].(map[string]any); sg["enabled"] != true || sg["key_id"] != "0123456789ABCDEF" {
		t.Fatalf("signing should be on with key id: %v", sg)
	}
	ms := res["machines"].([]any)
	if len(ms) != 1 {
		t.Fatalf("machines: %v", ms)
	}
	m := ms[0].(map[string]any)
	if m["installation"] != instA || m["collab_ceiling"] != "info" || m["require_signed"] != true {
		t.Fatalf("machine: %v", m)
	}
	_, nrec := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+nodeID, nil)
	want, _ := nrec["label"].(string)
	if want == "" {
		want, _ = nrec["machine"].(string)
	}
	if want == "" || m["label"] != want {
		t.Fatalf("machine label want %q (node label), got %v", want, m["label"])
	}
	nodes := m["nodes"].([]any)
	if len(nodes) != 1 || nodes[0].(map[string]any)["workspace_name"] != "Acme" {
		t.Fatalf("nodes: %v", nodes)
	}
	ps := res["projects"].([]any)
	if len(ps) != 1 || ps[0].(map[string]any)["sensitivity"] != "isolated" || ps[0].(map[string]any)["workspace_name"] != "Acme" {
		t.Fatalf("projects: %v", ps)
	}
}

func TestOwnerLimitTextHoldsUntilReportCarriesPlan(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, id := hub.NewNode(t, ws)
	if st, b := report(n, instA, map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Max"}}}); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	r := oneRes(t, hub, "node:"+id+"/plan:claude-code")
	if st, b := owner.Do(http.MethodPost, "/api/cote/resources/edit", map[string]any{"id": r["id"], "limit_text": "5h window", "credits": "12 USD"}); st != 200 {
		t.Fatalf("edit: %d %v", st, b)
	}
	report(n, instA, map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "remaining_pct": 30}}})
	r = oneRes(t, hub, "node:"+id+"/plan:claude-code")
	if r["limit_text"] != "5h window" || r["credits"] != "12 USD" {
		t.Fatalf("owner text wiped by report without those fields: %v", r)
	}
	report(n, instA, map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Pro"}}})
	r = oneRes(t, hub, "node:"+id+"/plan:claude-code")
	if r["limit_text"] != "Pro" || r["credits"] != "12 USD" {
		t.Fatalf("report with plan should replace limit_text only: %v", r)
	}
}

func TestUnsetSensitivityReportedAsIsolated(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	mustCreate(t, owner, "projects", map[string]any{"workspace": ws, "key": "demo-unset", "title": "demo-unset", "env": "dev"})
	_, res := owner.Do(http.MethodGet, "/api/cote/security/overview", nil)
	ps := res["projects"].([]any)
	if len(ps) != 1 || ps[0].(map[string]any)["sensitivity"] != "isolated" {
		t.Fatalf("unset sensitivity must read isolated: %v", ps)
	}
}

func TestInstallationIsPinnedOnFirstSet(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, id := hub.NewNode(t, ws)
	nodeInst := func() string {
		_, b := hub.Super.Do(http.MethodGet, "/api/collections/nodes/records/"+id, nil)
		return b["installation"].(string)
	}
	if st, b := report(n, instA, hwModelReport()); st != 200 {
		t.Fatalf("first report: %d %v", st, b)
	}
	hwBefore := oneRes(t, hub, "machine:"+instA+"/hardware")["updated"]
	// A resource report under a different id is refused, so it cannot overwrite machine A.
	body := hwModelReport()
	body["hardware"] = map[string]any{"os": "linux", "cpus": 2}
	body["machine_policy"] = map[string]any{"collab_ceiling": "act", "remote_collab_change": "direct"}
	if st, b := report(n, instB, body); st != http.StatusConflict || b["error"] != "installation_mismatch" {
		t.Fatalf("mismatched report: want 409 installation_mismatch, got %d %v", st, b)
	}
	if got := oneRes(t, hub, "machine:"+instA+"/hardware")["updated"]; got != hwBefore {
		t.Fatalf("machine A hardware was rewritten by a mismatched report")
	}
	if len(listRecs(t, hub, "machine_policy", "installation='"+instA+"'")) != 0 {
		t.Fatalf("a mismatched report wrote machine A's policy")
	}
	if st, _ := report(n, strings.ToUpper(instB), hwModelReport()); st != http.StatusConflict {
		t.Fatalf("an uppercase id must be compared case-insensitively, got %d", st)
	}
	// /me ignores a different id.
	n.DoWithHeaders(http.MethodGet, "/api/cote/me", nil, map[string]string{"X-Cote-Install": instB})
	if got := nodeInst(); got != instA {
		t.Fatalf("installation changed to %q, want pinned %q", got, instA)
	}
	if len(listRecs(t, hub, "resources", "key~'machine:"+instB+"'")) != 0 {
		t.Fatalf("a forged installation created resources")
	}
	if len(listRecs(t, hub, "machine_policy", "installation='"+instB+"'")) != 0 {
		t.Fatalf("a forged installation wrote a machine policy")
	}
	// Owner reset: clearing the field lets the next report set a new id.
	hub.Super.Do(http.MethodPatch, "/api/collections/nodes/records/"+id, map[string]any{"installation": ""})
	report(n, instB, hwModelReport())
	if got := nodeInst(); got != instB {
		t.Fatalf("after reset, installation = %q, want %q", got, instB)
	}
}

func TestNodeAccountSwitchReplacesPlanAccess(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n1, _ := hub.NewNode(t, ws)
	n2, _ := hub.NewNode(t, ws)
	q := func(h, fp string) map[string]any {
		m := map[string]any{"harness": h, "plan": "Max"}
		if fp != "" {
			m["account_fingerprint"] = fp
		}
		return map[string]any{"quotas": []any{m}}
	}
	fpA, fpB := "0123456789abcdef", "fedcba9876543210"
	report(n1, instA, q("claude-code", ""))
	report(n1, instA, q("claude-code", fpA))
	report(n2, instB, q("claude-code", fpA))
	report(n1, instA, q("claude-code", fpB))
	report(n1, instA, q("codex", fpA))
	a := oneRes(t, hub, "account:claude-code:"+fpA)["id"].(string)
	b := oneRes(t, hub, "account:claude-code:"+fpB)["id"].(string)
	if accessCount(t, hub, a) != 1 {
		t.Fatalf("account A should keep only node 2, got %d rows", accessCount(t, hub, a))
	}
	if accessCount(t, hub, b) != 1 {
		t.Fatalf("account B should have node 1")
	}
	if got := len(listRecs(t, hub, "resource_access", "resource.key~'/plan:claude-code'")); got != 0 {
		t.Fatalf("node 1's unfingerprinted plan should be dropped, %d rows left", got)
	}
	if accessCount(t, hub, oneRes(t, hub, "account:codex:"+fpA)["id"].(string)) != 1 {
		t.Fatalf("a plan for another harness must not be replaced")
	}
}

func TestCreditReportKeepsPlanAccess(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, _ := hub.NewNode(t, ws)
	report(n, instA, map[string]any{"quotas": []any{map[string]any{"harness": "codex", "plan": "Pro", "account_fingerprint": "0123456789abcdef"}}})
	report(n, instA, map[string]any{"session_items": []any{map[string]any{"category": "credit", "name": "Codex", "credits": "5", "account_fingerprint": "fedcba9876543210"}}})
	if accessCount(t, hub, oneRes(t, hub, "account:codex:0123456789abcdef")["id"].(string)) != 1 {
		t.Fatalf("a credit report must not drop plan access")
	}
}

// Two machines in two workspaces; B also shares one plan account with A.
func twoMachines(t *testing.T) (hub *Hub, owner *Client, nodeB, wsB string) {
	t.Helper()
	hub = startHubWithEnv(t, map[string]string{"COTE_TEST": "1"})
	owner = hub.NewUser(t)
	wsA := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	wsB = mustCreate(t, owner, "workspaces", map[string]any{"name": "Globex", "status_interval_min": 15})
	a, _ := hub.NewNode(t, wsA)
	b, nodeB := hub.NewNode(t, wsB)
	body := func(quotas ...any) map[string]any {
		r := hwModelReport()
		r["machine_policy"] = map[string]any{"collab_ceiling": "off", "remote_collab_change": "confirm"}
		r["quotas"] = quotas
		return r
	}
	shared := map[string]any{"harness": "claude-code", "plan": "Max", "account_fingerprint": "0123456789abcdef"}
	ownB := map[string]any{"harness": "codex", "plan": "Pro", "account_fingerprint": "fedcba9876543210"}
	if st, r := report(a, instA, body(shared)); st != 200 {
		t.Fatalf("report A: %d %v", st, r)
	}
	rb := body(shared, ownB)
	rb["session_items"] = []any{map[string]any{"category": "compute", "name": "demo-credits", "credits": "5 h"}}
	if st, r := report(b, instB, rb); st != 200 {
		t.Fatalf("report B: %d %v", st, r)
	}
	if got := len(getRes(t, owner, "")["machines"].([]any)); got != 2 {
		t.Fatalf("setup: want 2 machines, got %d", got)
	}
	return hub, owner, nodeB, wsB
}

// Only machine A and the account it uses are left on the Resources and Security pages.
func assertOnlyMachineA(t *testing.T, owner *Client) {
	t.Helper()
	res := getRes(t, owner, "")
	if ms := res["machines"].([]any); len(ms) != 1 || ms[0].(map[string]any)["installation"] != instA {
		t.Fatalf("want only machine A, got %v", ms)
	}
	acc := res["accounts"].([]any)
	if len(acc) != 1 || itemByKey(acc, "account:claude-code:0123456789abcdef") == nil {
		t.Fatalf("want only the account A still uses, got %v", acc)
	}
	if sum := res["summary"].(map[string]any); sum["machines_reporting"] != float64(1) || sum["local_models"] != float64(1) || sum["plans"] != float64(1) {
		t.Fatalf("summary counts a removed machine: %v", sum)
	}
	_, sec := owner.Do(http.MethodGet, "/api/cote/security/overview", nil)
	if ms := sec["machines"].([]any); len(ms) != 1 || ms[0].(map[string]any)["installation"] != instA {
		t.Fatalf("security page lists a removed machine: %v", ms)
	}
}

func runCron(t *testing.T, hub *Hub) {
	t.Helper()
	if st, b := hub.Anon.Do(http.MethodPost, "/api/cote/test/run-cron", nil); st != 200 {
		t.Fatalf("cron: %d %v", st, b)
	}
}

func TestDeletedMachineLeavesNoResources(t *testing.T) {
	hub, owner, nodeB, wsB := twoMachines(t)
	if st, b := owner.Do(http.MethodPost, "/api/cote/workspace/delete", map[string]any{
		"workspace_id": wsB, "confirm_name": "Globex", "force": true,
	}); st != 200 {
		t.Fatalf("delete workspace: %d %v", st, b)
	}
	assertOnlyMachineA(t, owner) // hidden at once, before any cleanup

	runCron(t, hub)
	assertOnlyMachineA(t, owner)
	if r := listRecs(t, hub, "resources", "installation='"+instB+"' || key~'node:"+nodeB+"/'"); len(r) != 0 {
		t.Fatalf("rows of the deleted machine kept: %v", r)
	}
	if r := listRecs(t, hub, "machine_policy", "installation='"+instB+"'"); len(r) != 0 {
		t.Fatalf("policy of the deleted machine kept: %v", r)
	}
	if r := listRecs(t, hub, "resources", "installation='"+instA+"'"); len(r) != 2 {
		t.Fatalf("machine A lost rows: %v", r)
	}

	// An account nobody uses may come back (account switch), so it goes only once it is archived.
	old := oneRes(t, hub, "account:codex:fedcba9876543210")
	if itemByKey(getRes(t, owner, "?gone=1")["accounts"].([]any), "account:codex:fedcba9876543210") == nil {
		t.Fatalf("unused account missing with gone=1")
	}
	hub.Super.Do(http.MethodPatch, "/api/collections/resources/records/"+old["id"].(string), map[string]any{
		"last_seen": time.Now().UTC().Add(-31 * 24 * time.Hour).Format("2006-01-02 15:04:05.000Z"),
	})
	runCron(t, hub)
	if r := listRecs(t, hub, "resources", "key='account:codex:fedcba9876543210'"); len(r) != 0 {
		t.Fatalf("unused account kept after 30 days: %v", r)
	}
}

func TestRevokedMachineIsHiddenButKept(t *testing.T) {
	hub, owner, nodeB, _ := twoMachines(t)
	if st, b := owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": nodeB}); st != 200 {
		t.Fatalf("revoke: %d %v", st, b)
	}
	assertOnlyMachineA(t, owner)
	runCron(t, hub)
	assertOnlyMachineA(t, owner)
	for coll, filter := range map[string]string{
		"machine_policy": "installation='" + instB + "'",
		"resources":      "key~'node:" + nodeB + "/credit'",
	} {
		if r := listRecs(t, hub, coll, filter); len(r) != 1 {
			t.Fatalf("%s of a revoked node must stay until it is pruned: %v", coll, r)
		}
	}
	if r := listRecs(t, hub, "resources", "installation='"+instB+"'"); len(r) != 2 {
		t.Fatalf("a revoked node still exists, its rows must stay: %v", r)
	}
	item := machineByInst(t, getRes(t, owner, "?gone=1"), instB)["items"].([]any)[0].(map[string]any)
	if item["archived"] != true {
		t.Fatalf("a revoked machine's row must read as gone: %v", item)
	}
}

func TestHostedModelsAreNotLocal(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	n, _ := hub.NewNode(t, ws)
	// An older CLI sends no flag: the next report from a new one reclassifies the same row.
	report(n, instA, map[string]any{"local_models": []any{map[string]any{"runtime": "ollama", "name": "demo-hosted"}}})
	if st, b := report(n, instA, map[string]any{"local_models": []any{
		map[string]any{"runtime": "ollama", "name": "demo-local", "hosted": "false"},
		map[string]any{"runtime": "ollama", "name": "demo-hosted", "hosted": true},
	}}); st != 200 {
		t.Fatalf("report: %d %v", st, b)
	}
	sum := getRes(t, owner, "")["summary"].(map[string]any)
	if sum["local_models"] != float64(1) || sum["hosted_models"] != float64(1) {
		t.Fatalf("summary: %v", sum)
	}
	for kind, want := range map[string]string{"local_model": "demo-local", "hosted_model": "demo-hosted"} {
		items := machineByInst(t, getRes(t, owner, "?kind="+kind), instA)["items"].([]any)
		if len(items) != 1 || items[0].(map[string]any)["name"] != want || items[0].(map[string]any)["kind"] != kind {
			t.Fatalf("kind=%s: want only %s, got %v", kind, want, items)
		}
	}
}

func planReport(pct int) map[string]any {
	return map[string]any{"quotas": []any{map[string]any{"harness": "claude-code", "plan": "Pro", "remaining_pct": pct}}}
}

// Deleting the machine whose plan row others were merged into must not undo the merge or lose an edit.
func TestCleanupKeepsMergeTargetOfLiveRows(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{"COTE_TEST": "1"})
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	ids := []string{}
	nodes := []string{}
	for i := 0; i < 3; i++ {
		n, id := hub.NewNode(t, ws)
		if st, b := report(n, "", planReport(50)); st != 200 {
			t.Fatalf("report: %d %v", st, b)
		}
		nodes = append(nodes, id)
		ids = append(ids, oneRes(t, hub, "node:"+id+"/plan:claude-code")["id"].(string))
	}
	for i := 0; i < 2; i++ { // a chain: 0 -> 1 -> 2
		if st, b := owner.Do(http.MethodPost, "/api/cote/resources/merge", map[string]any{"from": ids[i], "into": ids[i+1]}); st != 200 {
			t.Fatalf("merge: %d %v", st, b)
		}
	}
	for _, id := range nodes[1:] {
		if st, b := hub.Super.Do(http.MethodDelete, "/api/collections/nodes/records/"+id, nil); st != 204 {
			t.Fatalf("delete node: %d %v", st, b)
		}
	}
	if st, b := owner.Do(http.MethodPost, "/api/cote/resources/edit", map[string]any{"id": ids[2], "label": "Team plan", "remaining_pct": 12}); st != 200 {
		t.Fatalf("edit: %d %v", st, b)
	}
	runCron(t, hub)
	acc := getRes(t, owner, "")["accounts"].([]any)
	if len(acc) != 1 {
		t.Fatalf("want one merged row, got %v", acc)
	}
	if r := acc[0].(map[string]any); r["id"] != ids[2] || r["label"] != "Team plan" || r["remaining_pct"] != float64(12) {
		t.Fatalf("merged row lost its target or the edit: %v", r)
	}

	if st, b := hub.Super.Do(http.MethodDelete, "/api/collections/nodes/records/"+nodes[0], nil); st != 204 {
		t.Fatalf("delete last node: %d %v", st, b)
	}
	runCron(t, hub)
	if r := listRecs(t, hub, "resources", "id!=''"); len(r) != 0 {
		t.Fatalf("rows kept after the last machine is gone: %v", r)
	}
}

func TestMergedRowIgnoresRevokedMachinesReport(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	ws := mustCreate(t, owner, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 15})
	a, idA := hub.NewNode(t, ws)
	b, idB := hub.NewNode(t, ws)
	report(a, instA, planReport(75))
	report(b, instB, planReport(0)) // later, so it wins while B is active
	from := oneRes(t, hub, "node:"+idA+"/plan:claude-code")["id"]
	into := oneRes(t, hub, "node:"+idB+"/plan:claude-code")["id"]
	if st, r := owner.Do(http.MethodPost, "/api/cote/resources/merge", map[string]any{"from": from, "into": into}); st != 200 {
		t.Fatalf("merge: %d %v", st, r)
	}
	if st, r := owner.Do(http.MethodPost, "/api/cote/node/revoke", map[string]any{"node_id": idB}); st != 200 {
		t.Fatalf("revoke: %d %v", st, r)
	}
	acc := getRes(t, owner, "?machine="+instA)["accounts"].([]any)
	if len(acc) != 1 {
		t.Fatalf("filtering by the active machine must find the merged plan, got %v", acc)
	}
	if r := acc[0].(map[string]any); r["remaining_pct"] != float64(75) || r["status"] == "exhausted" {
		t.Fatalf("a revoked machine's report still sets the value: %v", r)
	}
}
