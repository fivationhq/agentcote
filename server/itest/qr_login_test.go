package itest

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestQRLoginCreateRedeemSingleUseAndRevoke(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 5,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	// 1. Auth guards on create, status, revoke
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/create", map[string]any{}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon qr/create, got %d", st)
	}
	if st, _ := nodeClient.Do(http.MethodPost, "/api/cote/auth/qr/create", map[string]any{}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for node qr/create, got %d", st)
	}
	if st, _ := hub.Anon.Do(http.MethodGet, "/api/cote/auth/qr/status?id=abc", nil); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon qr/status, got %d", st)
	}
	if st, _ := nodeClient.Do(http.MethodPost, "/api/cote/auth/qr/revoke", map[string]any{}); st != http.StatusForbidden {
		t.Fatalf("expected 403 for node qr/revoke, got %d", st)
	}

	// 2. Owner creates QR
	st, created := owner.Do(http.MethodPost, "/api/cote/auth/qr/create", map[string]any{})
	if st != http.StatusOK {
		t.Fatalf("expected 200 on qr/create, got %d %v", st, created)
	}
	qrID, _ := created["id"].(string)
	code, _ := created["code"].(string)
	loginURL, _ := created["login_url"].(string)
	svgURL, _ := created["qr_svg_data_url"].(string)

	if qrID == "" {
		t.Fatalf("expected non-empty id, got %v", created)
	}
	if !regexp.MustCompile(`^[A-Z2-9]{4}-[A-Z2-9]{4}$`).MatchString(code) {
		t.Fatalf("expected XXXX-XXXX code, got %q", code)
	}
	if !strings.Contains(loginURL, "/#/login?qr=") {
		t.Fatalf("expected login_url to contain /#/login?qr=, got %q", loginURL)
	}
	if !strings.HasPrefix(svgURL, "data:image/svg+xml;base64,") {
		t.Fatalf("expected SVG data URL, got %q", svgURL[:min(40, len(svgURL))])
	}
	parts := strings.SplitN(loginURL, "/#/login?qr=", 2)
	qrToken := parts[1]

	// 3. Status is pending
	st, statBody := owner.Do(http.MethodGet, "/api/cote/auth/qr/status?id="+qrID, nil)
	if st != http.StatusOK || statBody["status"] != "pending" {
		t.Fatalf("expected status=pending, got %d %v", st, statBody)
	}

	// 4. Public redeem with token succeeds and yields valid owner JWT
	st, redeemed := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{
		"token": qrToken,
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 on qr/redeem token, got %d %v", st, redeemed)
	}
	mobileJWT, _ := redeemed["token"].(string)
	if mobileJWT == "" {
		t.Fatalf("expected non-empty JWT on qr/redeem, got %v", redeemed)
	}
	mobileClient := newClient(hub.URL, mobileJWT)
	if st, body := mobileClient.Do(http.MethodGet, "/api/cote/status", nil); st != http.StatusOK {
		t.Fatalf("expected 200 on /api/cote/status with mobile JWT, got %d %v", st, body)
	}

	// 5. Replay of token or code fails, status is used
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"token": qrToken}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 on token replay, got %d", st)
	}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"code": code}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 on code replay after token redeem, got %d", st)
	}
	st, statBody = owner.Do(http.MethodGet, "/api/cote/auth/qr/status?id="+qrID, nil)
	if st != http.StatusOK || statBody["status"] != "used" {
		t.Fatalf("expected status=used, got %d %v", st, statBody)
	}

	// 6. Second QR redeemed via short code (lowercase without hyphen)
	st, created2 := owner.Do(http.MethodPost, "/api/cote/auth/qr/create", map[string]any{})
	if st != http.StatusOK {
		t.Fatalf("expected 200 on second qr/create, got %d %v", st, created2)
	}
	code2, _ := created2["code"].(string)
	normalizedInput := strings.ToLower(strings.ReplaceAll(code2, "-", ""))
	st, redeemed2 := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{
		"code": normalizedInput,
	})
	if st != http.StatusOK {
		t.Fatalf("expected 200 on qr/redeem code, got %d %v", st, redeemed2)
	}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"code": code2}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 on code replay, got %d", st)
	}

	// 7. Third QR revoked before redeem
	st, created3 := owner.Do(http.MethodPost, "/api/cote/auth/qr/create", map[string]any{})
	if st != http.StatusOK {
		t.Fatalf("expected 200 on third qr/create, got %d %v", st, created3)
	}
	id3, _ := created3["id"].(string)
	code3, _ := created3["code"].(string)
	st, revBody := owner.Do(http.MethodPost, "/api/cote/auth/qr/revoke", map[string]any{"id": id3})
	if st != http.StatusOK || revBody["revoked"] != float64(1) {
		t.Fatalf("expected revoked=1, got %d %v", st, revBody)
	}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"code": code3}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 on revoked qr redeem, got %d", st)
	}
	st, statBody = owner.Do(http.MethodGet, "/api/cote/auth/qr/status?id="+id3, nil)
	if st != http.StatusOK || statBody["status"] != "revoked" {
		t.Fatalf("expected status=revoked, got %d %v", st, statBody)
	}

	// 8. Brute-force lockout on 5 wrong codes
	st, created4 := owner.Do(http.MethodPost, "/api/cote/auth/qr/create", map[string]any{})
	if st != http.StatusOK {
		t.Fatalf("expected 200 on fourth qr/create, got %d %v", st, created4)
	}
	code4, _ := created4["code"].(string)
	for i := 0; i < 4; i++ {
		if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"code": "AAAA-BBBB"}); st != http.StatusUnauthorized {
			t.Fatalf("attempt %d: expected 401, got %d", i+1, st)
		}
	}
	if st, lockBody := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"code": "AAAA-BBBB"}); st != http.StatusTooManyRequests || lockBody["error"] != "qr_code_locked" {
		t.Fatalf("expected 429 qr_code_locked on 5th bad code, got %d %v", st, lockBody)
	}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/qr/redeem", map[string]any{"code": code4}); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 after lockout even with valid code, got %d", st)
	}
}

func TestDebugEndpointAuthAndRedaction(t *testing.T) {
	hub := startHub(t)
	owner := hub.NewUser(t)
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"status_interval_min": 5,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	if st, _ := hub.Anon.Do(http.MethodGet, "/api/cote/debug", nil); st != http.StatusUnauthorized {
		t.Fatalf("expected 401 for anon /api/cote/debug, got %d", st)
	}
	if st, _ := nodeClient.Do(http.MethodGet, "/api/cote/debug", nil); st != http.StatusForbidden {
		t.Fatalf("expected 403 for node /api/cote/debug, got %d", st)
	}

	st, body := owner.Do(http.MethodGet, "/api/cote/debug", nil)
	if st != http.StatusOK {
		t.Fatalf("expected 200 for owner /api/cote/debug, got %d %v", st, body)
	}
	for _, key := range []string{"server_version", "mfa_mode", "queue_counts", "recent_sessions", "recent_messages", "nodes"} {
		if _, ok := body[key]; !ok {
			t.Fatalf("missing key %q in /api/cote/debug response: %v", key, body)
		}
	}

	raw, _ := json.Marshal(body)
	rawStr := string(raw)
	for _, forbidden := range []string{"api_token_hash", "passwordHash", "recovery_hashes", "tokenKey"} {
		if strings.Contains(rawStr, forbidden) {
			t.Fatalf("debug endpoint leaked forbidden field %q: %s", forbidden, rawStr)
		}
	}
}
