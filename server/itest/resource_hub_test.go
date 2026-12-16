package itest

import (
	"net/http"
	"net/url"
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
	q := func(h string) map[string]any { return map[string]any{"harness": h, "plan": "Max", "account_fingerprint": "0123456789abcdef"} }
	c := func(n string) map[string]any { return map[string]any{"category": "credit", "name": n, "credits": "5 CU", "account_fingerprint": "fedcba9876543210"} }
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
