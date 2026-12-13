package itest

import (
	"net/http"
	"testing"
)

func TestAdminBlockedFromEdge(t *testing.T) {
	hub := startHub(t)
	edgeHeaders := map[string]string{
		"Fly-Forwarded-Port": "443",
	}

	// Blocked with Fly-Forwarded-Port header
	stUI, bodyUI := hub.Anon.DoWithHeaders(http.MethodGet, "/_/", nil, edgeHeaders)
	if stUI != http.StatusForbidden {
		t.Fatalf("expected 403 for GET /_/ with Fly-Forwarded-Port, got %d %v", stUI, bodyUI)
	}

	stSuper, bodySuper := hub.Anon.DoWithHeaders(
		http.MethodPost,
		"/api/collections/_superusers/auth-with-password",
		map[string]any{"identity": "super@example.com", "password": "superpass1234"},
		edgeHeaders,
	)
	if stSuper != http.StatusForbidden {
		t.Fatalf("expected 403 for superuser auth with Fly-Forwarded-Port, got %d %v", stSuper, bodySuper)
	}

	// Allowed without Fly-Forwarded-Port header (e.g. via fly proxy / loopback)
	stDirectUI, _ := hub.Anon.Do(http.MethodGet, "/_/", nil)
	if stDirectUI != http.StatusOK {
		t.Fatalf("expected 200 for GET /_/ without Fly-Forwarded-Port, got %d", stDirectUI)
	}

	stDirectSuper, bodyDirectSuper := hub.Anon.Do(
		http.MethodPost,
		"/api/collections/_superusers/auth-with-password",
		map[string]any{"identity": "super@example.com", "password": "superpass1234"},
	)
	if stDirectSuper == http.StatusForbidden || stDirectSuper != http.StatusOK {
		t.Fatalf("expected 200 for superuser auth without Fly-Forwarded-Port, got %d %v", stDirectSuper, bodyDirectSuper)
	}
}
