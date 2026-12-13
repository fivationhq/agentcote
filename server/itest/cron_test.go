package itest

import (
	"net/http"
	"testing"
	"time"
)

func TestStaleMarksWorkingOnly(t *testing.T) {
	t.Run("marks working stale and wipes expired enrollment credentials", func(t *testing.T) {
		hub := startHubWithEnv(t, map[string]string{
			"COTE_TEST":      "1",
			"COTE_STALE_MIN": "0",
		})
		wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
			"name":                "Acme",
			"status_interval_min": 30,
		})
		projID := mustCreate(t, hub.Super, "projects", map[string]any{
			"workspace": wsID,
			"key":       "github.com/acme/demo-cron",
			"title":     "Demo Cron",
			"env":       "dev",
		})
		_, nodeID := hub.NewNode(t, wsID)

		past := time.Now().UTC().Add(-2 * time.Minute).Format(time.RFC3339)

		sessWorkingID := mustCreate(t, hub.Super, "sessions", map[string]any{
			"node":               nodeID,
			"project":            projID,
			"harness_session_id": "cron-working",
			"state":              "working",
			"last_event_at":      past,
		})
		sessIdleID := mustCreate(t, hub.Super, "sessions", map[string]any{
			"node":               nodeID,
			"project":            projID,
			"harness_session_id": "cron-idle",
			"state":              "idle",
			"last_event_at":      past,
		})
		sessNeedsID := mustCreate(t, hub.Super, "sessions", map[string]any{
			"node":               nodeID,
			"project":            projID,
			"harness_session_id": "cron-needs",
			"state":              "needs_you",
			"last_event_at":      past,
		})

		expiredEnrollID := mustCreate(t, hub.Super, "enrollments", map[string]any{
			"code_hash":        "expired-code-hash",
			"poll_secret_hash": "expired-poll-hash",
			"machine":          "demo-expired",
			"harness":          "claude-code",
			"expires":          "2020-01-01 00:00:00.000Z",
			"status":           "approved",
			"credentials":      []map[string]any{{"password": "should-be-wiped"}},
		})

		status, body := hub.Anon.Do(http.MethodPost, "/api/cote/test/run-cron", nil)
		if status != http.StatusOK {
			t.Fatalf("expected 200 from /api/cote/test/run-cron, got %d %v", status, body)
		}

		// working -> stale
		_, rWork := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessWorkingID, nil)
		if rWork["state"] != "stale" {
			t.Fatalf("expected working session to become stale, got %v", rWork["state"])
		}
		// idle -> unchanged
		_, rIdle := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessIdleID, nil)
		if rIdle["state"] != "idle" {
			t.Fatalf("expected idle session unchanged, got %v", rIdle["state"])
		}
		// needs_you -> unchanged
		_, rNeeds := hub.Super.Do(http.MethodGet, "/api/collections/sessions/records/"+sessNeedsID, nil)
		if rNeeds["state"] != "needs_you" {
			t.Fatalf("expected needs_you session unchanged, got %v", rNeeds["state"])
		}

		// expired enrollment credentials wiped
		_, rEnroll := hub.Super.Do(http.MethodGet, "/api/collections/enrollments/records/"+expiredEnrollID, nil)
		if creds := rEnroll["credentials"]; creds != nil {
			if arr, ok := creds.([]any); !ok || len(arr) != 0 {
				t.Fatalf("expected expired enrollment credentials wiped, got %#v", creds)
			}
		}
	})

	t.Run("run-cron route disabled without COTE_TEST=1", func(t *testing.T) {
		hub := startHub(t)
		status, body := hub.Anon.Do(http.MethodPost, "/api/cote/test/run-cron", nil)
		if status != http.StatusNotFound {
			t.Fatalf("expected 404 when COTE_TEST is unset, got %d %v", status, body)
		}
	})
}
