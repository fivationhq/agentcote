package itest

import (
	"net/http"
	"testing"
)

func TestHealth(t *testing.T) {
	hub := startHub(t)

	status, body := hub.Anon.Do(http.MethodGet, "/api/health", nil)
	if status != http.StatusOK {
		t.Fatalf("expected 200 from /api/health, got %d (body=%v)", status, body)
	}
}
