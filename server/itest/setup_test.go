package itest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

var setupLinkRe = regexp.MustCompile(`SETUP LINK:\s+\S+/#/setup/([A-Za-z0-9]+)`)

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func extractSetupToken(t *testing.T, hub *Hub) string {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		logs := hub.Logs()
		if m := setupLinkRe.FindStringSubmatch(logs); len(m) == 2 {
			return m[1]
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("did not find SETUP LINK in hub logs:\n%s", hub.Logs())
	return ""
}

func TestSetupCreatesOwnerOnce(t *testing.T) {
	hub := startHub(t)

	token := extractSetupToken(t, hub)
	if len(token) != 32 {
		t.Fatalf("expected 32-char setup token, got len=%d (%q)", len(token), token)
	}

	// SMTP check with valid unused token -> 200 and sends test email
	prevEmails := hub.SMTP.Count()
	chkStatus, chkBody := hub.Anon.DoWithHeaders(http.MethodGet, "/api/hub/setup/smtp-check", nil, map[string]string{
		"X-Setup-Token": token,
	})
	if chkStatus != http.StatusOK {
		t.Fatalf("expected 200 from smtp-check, got %d (body=%v)", chkStatus, chkBody)
	}
	_ = hub.SMTP.WaitForEmail(t, prevEmails, 5*time.Second)

	// POST /api/hub/setup -> 200 with mfa_required: true
	status, body := hub.Anon.Do(http.MethodPost, "/api/hub/setup", map[string]any{
		"token":    token,
		"email":    "owner@example.com",
		"password": "StrongPassword123!",
		"name":     "Demo Owner",
	})
	if status != http.StatusOK {
		t.Fatalf("expected 200 from /api/hub/setup, got %d (body=%v)", status, body)
	}
	if mfaReq, _ := body["mfa_required"].(bool); !mfaReq {
		t.Fatalf("expected mfa_required=true in setup response, got %v", body)
	}

	// smtp-check with same token now -> 403
	chkStatus2, chkBody2 := hub.Anon.DoWithHeaders(http.MethodGet, "/api/hub/setup/smtp-check", nil, map[string]string{
		"X-Setup-Token": token,
	})
	if chkStatus2 != http.StatusForbidden {
		t.Fatalf("expected 403 from smtp-check after setup, got %d (body=%v)", chkStatus2, chkBody2)
	}

	// POST /api/hub/setup again with same token -> 403
	status2, body2 := hub.Anon.Do(http.MethodPost, "/api/hub/setup", map[string]any{
		"token":    token,
		"email":    "owner2@example.com",
		"password": "StrongPassword123!",
		"name":     "Second Owner",
	})
	if status2 != http.StatusForbidden {
		t.Fatalf("expected 403 on reused setup token, got %d (body=%v)", status2, body2)
	}

	// Seed a second unused token via superuser; POST /api/hub/setup -> 403 because user already exists
	secondToken := "SECONDUNUSEDTOKEN23456789ABCDEFG"
	mustCreate(t, hub.Super, "setup_tokens", map[string]any{
		"token_hash": sha256Hex(secondToken),
		"used":       false,
	})
	status3, body3 := hub.Anon.Do(http.MethodPost, "/api/hub/setup", map[string]any{
		"token":    secondToken,
		"email":    "owner3@example.com",
		"password": "StrongPassword123!",
		"name":     "Third Owner",
	})
	if status3 != http.StatusForbidden {
		t.Fatalf("expected 403 with second token when owner already exists, got %d (body=%v)", status3, body3)
	}
}

func TestSetupRequiresSMTP(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{
		"SMTP_HOST": "",
		"SMTP_PORT": "",
		"SMTP_USER": "",
		"SMTP_PASS": "",
		"SMTP_FROM": "",
	})

	token := extractSetupToken(t, hub)

	status, body := hub.Anon.Do(http.MethodPost, "/api/hub/setup", map[string]any{
		"token":    token,
		"email":    "owner@example.com",
		"password": "StrongPassword123!",
		"name":     "Demo Owner",
	})
	if status != http.StatusPreconditionFailed {
		t.Fatalf("expected 412 when SMTP is unconfigured, got %d (body=%v)", status, body)
	}
	errCode, _ := body["error"].(string)
	if errCode != "smtp_required" {
		t.Fatalf("expected error=smtp_required, got %v", body)
	}
}

func TestSetupTokenNotInDB(t *testing.T) {
	hub := startHub(t)

	rawToken := extractSetupToken(t, hub)

	status, body := hub.Super.Do(http.MethodGet, "/api/collections/setup_tokens/records", nil)
	if status != http.StatusOK {
		t.Fatalf("super list setup_tokens failed: %d %v", status, body)
	}
	items, _ := body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected exactly 1 setup_tokens record, got %d (%v)", len(items), body)
	}
	rec, _ := items[0].(map[string]any)
	if rec["token_hash"] != sha256Hex(rawToken) {
		t.Fatalf("token_hash mismatch: got %v, want %s", rec["token_hash"], sha256Hex(rawToken))
	}
	if used, _ := rec["used"].(bool); used {
		t.Fatalf("expected used=false before setup, got true")
	}

	rawJSON, _ := json.Marshal(rec)
	if strings.Contains(string(rawJSON), rawToken) {
		t.Fatalf("raw setup token leaked into setup_tokens record JSON: %s", string(rawJSON))
	}
}
