package itest

import (
	"net/http"
	"testing"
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
