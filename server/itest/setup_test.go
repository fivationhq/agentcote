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
	chkStatus, chkBody := hub.Anon.DoWithHeaders(http.MethodGet, "/api/cote/setup/smtp-check", nil, map[string]string{
		"X-Setup-Token": token,
	})
	if chkStatus != http.StatusOK {
		t.Fatalf("expected 200 from smtp-check, got %d (body=%v)", chkStatus, chkBody)
	}
	_ = hub.SMTP.WaitForEmail(t, prevEmails, 5*time.Second)

	// POST /api/cote/setup -> 200 with mfa_required: true
	status, body := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
		"token":    token,
		"email":    "owner@example.com",
		"password": "StrongPassword123!",
		"name":     "Demo Owner",
	})
	if status != http.StatusOK {
		t.Fatalf("expected 200 from /api/cote/setup, got %d (body=%v)", status, body)
	}
	if mfaReq, _ := body["mfa_required"].(bool); !mfaReq {
		t.Fatalf("expected mfa_required=true in setup response, got %v", body)
	}

	// smtp-check with same token now -> 403
	chkStatus2, chkBody2 := hub.Anon.DoWithHeaders(http.MethodGet, "/api/cote/setup/smtp-check", nil, map[string]string{
		"X-Setup-Token": token,
	})
	if chkStatus2 != http.StatusForbidden {
		t.Fatalf("expected 403 from smtp-check after setup, got %d (body=%v)", chkStatus2, chkBody2)
	}

	// POST /api/cote/setup again with same token -> 403
	status2, body2 := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
		"token":    token,
		"email":    "owner2@example.com",
		"password": "StrongPassword123!",
		"name":     "Second Owner",
	})
	if status2 != http.StatusForbidden {
		t.Fatalf("expected 403 on reused setup token, got %d (body=%v)", status2, body2)
	}

	// Seed a second unused token via superuser; POST /api/cote/setup -> 403 because user already exists
	secondToken := "SECONDUNUSEDTOKEN23456789ABCDEFG"
	mustCreate(t, hub.Super, "setup_tokens", map[string]any{
		"token_hash": sha256Hex(secondToken),
		"used":       false,
	})
	status3, body3 := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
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

	status, body := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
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

func TestLocalNoMFAAllowsPasswordOnlyOnLoopback(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{
		"COTE_LOCAL_NO_MFA": "1",
		"SMTP_HOST":        "",
		"SMTP_PORT":        "",
		"SMTP_USER":        "",
		"SMTP_PASS":        "",
		"SMTP_FROM":        "",
	})

	token := extractSetupToken(t, hub)

	status, body := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
		"token":    token,
		"email":    "owner@example.com",
		"password": "StrongPassword123!",
		"name":     "Demo Owner",
	})
	if status != http.StatusOK {
		t.Fatalf("expected 200 from /api/cote/setup in local no-MFA mode, got %d (body=%v)", status, body)
	}
	if mfaReq, ok := body["mfa_required"].(bool); !ok || mfaReq {
		t.Fatalf("expected mfa_required=false in local no-MFA setup response, got %v", body)
	}

	// Password-only auth should immediately succeed with a token (no OTP).
	authStatus, authBody := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "StrongPassword123!",
	})
	if authStatus != http.StatusOK {
		t.Fatalf("expected 200 from password-only auth in local no-MFA mode, got %d (body=%v)", authStatus, authBody)
	}
	jwt, _ := authBody["token"].(string)
	if jwt == "" {
		t.Fatalf("expected non-empty token from password-only auth, got %v", authBody)
	}

	// Owner token should be able to create a workspace.
	owner := newClient(hub.URL, jwt)
	wsStatus, wsBody := owner.Do(http.MethodPost, "/api/collections/workspaces/records", map[string]any{
		"name": "Personal",
	})
	if wsStatus != http.StatusOK {
		t.Fatalf("expected 200 creating workspace with password-only owner token, got %d (body=%v)", wsStatus, wsBody)
	}
}

func TestLocalNoMFARejectedForPublicURL(t *testing.T) {
	t.Run("public_app_url", func(t *testing.T) {
		hub := startHubWithEnv(t, map[string]string{
			"COTE_LOCAL_NO_MFA": "1",
			"APP_URL":          "https://hub.example.com",
			"SMTP_HOST":        "",
			"SMTP_PORT":        "",
			"SMTP_USER":        "",
			"SMTP_PASS":        "",
			"SMTP_FROM":        "",
		})

		token := extractSetupToken(t, hub)

		status, body := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
			"token":    token,
			"email":    "owner@example.com",
			"password": "StrongPassword123!",
			"name":     "Demo Owner",
		})
		if status != http.StatusPreconditionFailed {
			t.Fatalf("expected 412 when APP_URL is public even with COTE_LOCAL_NO_MFA=1, got %d (body=%v)", status, body)
		}
		if body["error"] != "smtp_required" {
			t.Fatalf("expected error=smtp_required, got %v", body)
		}
	})

	t.Run("fly_env", func(t *testing.T) {
		hub := startHubWithEnv(t, map[string]string{
			"COTE_LOCAL_NO_MFA": "1",
			"FLY_APP_NAME":     "demo-hub",
			"SMTP_HOST":        "",
			"SMTP_PORT":        "",
			"SMTP_USER":        "",
			"SMTP_PASS":        "",
			"SMTP_FROM":        "",
		})

		token := extractSetupToken(t, hub)

		status, body := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
			"token":    token,
			"email":    "owner@example.com",
			"password": "StrongPassword123!",
			"name":     "Demo Owner",
		})
		if status != http.StatusPreconditionFailed {
			t.Fatalf("expected 412 when FLY_APP_NAME is set even with COTE_LOCAL_NO_MFA=1, got %d (body=%v)", status, body)
		}
		if body["error"] != "smtp_required" {
			t.Fatalf("expected error=smtp_required, got %v", body)
		}
	})
}

func TestSetupCreatesStarterWorkspaces(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{
		"COTE_LOCAL_NO_MFA": "1",
		"SMTP_HOST":        "",
		"SMTP_PORT":        "",
		"SMTP_USER":        "",
		"SMTP_PASS":        "",
		"SMTP_FROM":        "",
	})

	token := extractSetupToken(t, hub)

	status, body := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
		"token":      token,
		"email":      "owner@example.com",
		"password":   "StrongPassword123!",
		"name":       "Demo Owner",
		"workspaces": []string{"Personal", "Acme", "Personal", ""},
	})
	if status != http.StatusOK {
		t.Fatalf("expected 200 from /api/cote/setup, got %d (body=%v)", status, body)
	}
	if body["workspaces_created"] != float64(2) {
		t.Fatalf("expected workspaces_created=2, got %v (body=%v)", body["workspaces_created"], body)
	}

	// Authenticate as owner and list workspaces
	authStatus, authBody := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "StrongPassword123!",
	})
	if authStatus != http.StatusOK {
		t.Fatalf("owner auth failed: %d %v", authStatus, authBody)
	}
	owner := newClient(hub.URL, authBody["token"].(string))

	wsStatus, wsBody := owner.Do(http.MethodGet, "/api/collections/workspaces/records", nil)
	if wsStatus != http.StatusOK {
		t.Fatalf("list workspaces failed: %d %v", wsStatus, wsBody)
	}
	items, _ := wsBody["items"].([]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 workspaces, got %d (%v)", len(items), wsBody)
	}
	seen := map[string]bool{}
	for _, raw := range items {
		m, _ := raw.(map[string]any)
		name, _ := m["name"].(string)
		seen[name] = true
		if m["status_interval_min"] != float64(30) {
			t.Fatalf("expected status_interval_min=30 for %s, got %v", name, m["status_interval_min"])
		}
		if color, _ := m["color"].(string); !strings.HasPrefix(color, "#") || len(color) != 7 {
			t.Fatalf("expected hex color for %s, got %q", name, color)
		}
	}
	if !seen["Personal"] || !seen["Acme"] {
		t.Fatalf("expected Personal and Acme workspaces, got %v", seen)
	}
}
