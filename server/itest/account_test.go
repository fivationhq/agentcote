package itest

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAccountSecurityEndpoints(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{
		"SMTP_HOST": "",
		"SMTP_PORT": "",
		"SMTP_USER": "",
		"SMTP_PASS": "",
		"SMTP_FROM": "",
	})

	token := extractSetupToken(t, hub)

	// Setup owner with Authenticator TOTP MFA (zero SMTP)
	initSt, initBody := hub.Anon.Do(http.MethodPost, "/api/cote/setup/totp-init", map[string]any{
		"token": token,
		"email": "owner@example.com",
	})
	if initSt != http.StatusOK {
		t.Fatalf("totp-init failed: %d %v", initSt, initBody)
	}
	secret1, _ := initBody["secret"].(string)
	curStep := time.Now().Unix() / 30
	setupCode := computeTestTOTP(t, secret1, curStep)

	setupSt, setupBody := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
		"token":       token,
		"email":       "owner@example.com",
		"password":    "OldPassword123!",
		"name":        "Demo Owner",
		"workspaces":  []string{"Personal"},
		"mfa_method":  "totp",
		"totp_secret": secret1,
		"totp_code":   setupCode,
	})
	if setupSt != http.StatusOK {
		t.Fatalf("setup failed: %d %v", setupSt, setupBody)
	}
	rawRec1, _ := setupBody["recovery_codes"].([]any)
	oldRecCode, _ := rawRec1[0].(string)

	// Log in as owner via password + TOTP
	_, pwBody := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "OldPassword123!",
	})
	mfaID, _ := pwBody["mfaId"].(string)
	loginSt, loginBody := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID,
		"code":  computeTestTOTP(t, secret1, curStep+1),
	})
	if loginSt != http.StatusOK {
		t.Fatalf("owner TOTP login failed: %d %v", loginSt, loginBody)
	}
	oldJWT, _ := loginBody["token"].(string)
	owner := newClient(hub.URL, oldJWT)

	// Seed a workspace and node to verify nodes are denied
	wsID := mustCreate(t, hub.Super, "workspaces", map[string]any{
		"name":                "Acme",
		"color":               "#2563eb",
		"status_interval_min": 30,
	})
	nodeClient, _ := hub.NewNode(t, wsID)

	// 1. Anonymous & Node denied on all 5 endpoints
	endpoints := []struct {
		method string
		path   string
		body   map[string]any
	}{
		{http.MethodGet, "/api/cote/account", nil},
		{http.MethodPost, "/api/cote/account/password", map[string]any{"current_password": "x", "new_password": "NewPassword123!", "new_password_confirm": "NewPassword123!"}},
		{http.MethodPost, "/api/cote/account/totp/init", map[string]any{"current_password": "x"}},
		{http.MethodPost, "/api/cote/account/totp/confirm", map[string]any{"current_password": "x", "totp_secret": secret1, "totp_code": "123456"}},
		{http.MethodPost, "/api/cote/account/totp/recovery-codes", map[string]any{"current_password": "x"}},
	}
	for _, ep := range endpoints {
		if st, _ := hub.Anon.Do(ep.method, ep.path, ep.body); st != http.StatusUnauthorized {
			t.Fatalf("expected 401 for anon on %s %s, got %d", ep.method, ep.path, st)
		}
		if st, _ := nodeClient.Do(ep.method, ep.path, ep.body); st != http.StatusForbidden {
			t.Fatalf("expected 403 for node on %s %s, got %d", ep.method, ep.path, st)
		}
	}

	// 2. GET /api/cote/account returns metadata, no secret
	accSt, accBody := owner.Do(http.MethodGet, "/api/cote/account", nil)
	if accSt != http.StatusOK {
		t.Fatalf("GET /api/cote/account failed: %d %v", accSt, accBody)
	}
	if accBody["email"] != "owner@example.com" || accBody["totp_enabled"] != true || accBody["recovery_codes_remaining"] != float64(8) {
		t.Fatalf("unexpected /api/cote/account body: %v", accBody)
	}
	if _, leaked := accBody["secret"]; leaked {
		t.Fatalf("TOTP secret leaked in /api/cote/account: %v", accBody)
	}

	// 3. Password change validation & token rotation
	if st, _ := owner.Do(http.MethodPost, "/api/cote/account/password", map[string]any{
		"current_password":     "WrongPass123!",
		"new_password":         "NewPassword123!",
		"new_password_confirm": "NewPassword123!",
	}); st != http.StatusForbidden {
		t.Fatalf("expected 403 on wrong current_password, got %d", st)
	}
	if st, _ := owner.Do(http.MethodPost, "/api/cote/account/password", map[string]any{
		"current_password":     "OldPassword123!",
		"new_password":         "short",
		"new_password_confirm": "short",
	}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 on short password, got %d", st)
	}
	if st, _ := owner.Do(http.MethodPost, "/api/cote/account/password", map[string]any{
		"current_password":     "OldPassword123!",
		"new_password":         "NewPassword123!",
		"new_password_confirm": "DifferentPass123!",
	}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 on mismatched password, got %d", st)
	}

	chgSt, chgBody := owner.Do(http.MethodPost, "/api/cote/account/password", map[string]any{
		"current_password":     "OldPassword123!",
		"new_password":         "NewPassword123!",
		"new_password_confirm": "NewPassword123!",
	})
	if chgSt != http.StatusOK {
		t.Fatalf("password change failed: %d %v", chgSt, chgBody)
	}
	newJWT, _ := chgBody["token"].(string)
	if newJWT == "" || newJWT == oldJWT {
		t.Fatalf("expected fresh JWT after password change, got %v", chgBody)
	}
	// Old JWT must now be rejected (tokenKey rotated)
	if st, _ := owner.Do(http.MethodGet, "/api/cote/account", nil); st != http.StatusUnauthorized {
		t.Fatalf("expected old JWT to be rejected (401) after password change, got %d", st)
	}
	owner = newClient(hub.URL, newJWT)
	if st, _ := owner.Do(http.MethodGet, "/api/cote/account", nil); st != http.StatusOK {
		t.Fatalf("expected new JWT to work on /api/cote/account, got %d", st)
	}

	// 4. TOTP migration (init + confirm)
	if st, _ := owner.Do(http.MethodPost, "/api/cote/account/totp/init", map[string]any{
		"current_password": "OldPassword123!",
	}); st != http.StatusForbidden {
		t.Fatalf("expected 403 on totp/init with old password, got %d", st)
	}
	rotInitSt, rotInitBody := owner.Do(http.MethodPost, "/api/cote/account/totp/init", map[string]any{
		"current_password": "NewPassword123!",
	})
	if rotInitSt != http.StatusOK {
		t.Fatalf("totp/init failed: %d %v", rotInitSt, rotInitBody)
	}
	secret2, _ := rotInitBody["secret"].(string)
	qrURL2, _ := rotInitBody["qr_svg_data_url"].(string)
	if len(secret2) < 32 || secret2 == secret1 || !strings.HasPrefix(qrURL2, "data:image/svg+xml;base64,") {
		t.Fatalf("unexpected totp/init payload: %v", rotInitBody)
	}

	// Bad 6-digit code -> 400 (does not replace existing secret)
	if st, _ := owner.Do(http.MethodPost, "/api/cote/account/totp/confirm", map[string]any{
		"current_password": "NewPassword123!",
		"totp_secret":      secret2,
		"totp_code":        "000000",
	}); st != http.StatusBadRequest {
		t.Fatalf("expected 400 on bad totp_code in confirm, got %d", st)
	}

	// Valid 6-digit code -> 200 + 8 fresh recovery codes
	rotConfSt, rotConfBody := owner.Do(http.MethodPost, "/api/cote/account/totp/confirm", map[string]any{
		"current_password": "NewPassword123!",
		"totp_secret":      secret2,
		"totp_code":        computeTestTOTP(t, secret2, curStep),
	})
	if rotConfSt != http.StatusOK {
		t.Fatalf("totp/confirm failed: %d %v", rotConfSt, rotConfBody)
	}
	rawRec2, _ := rotConfBody["recovery_codes"].([]any)
	if len(rawRec2) != 8 {
		t.Fatalf("expected 8 new recovery codes, got %d", len(rawRec2))
	}
	newRecCode, _ := rawRec2[0].(string)

	// Old recovery code must now fail, new TOTP secret succeeds
	_, pwBody2 := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "NewPassword123!",
	})
	mfaID2, _ := pwBody2["mfaId"].(string)
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID2,
		"code":  oldRecCode,
	}); st != http.StatusUnauthorized {
		t.Fatalf("expected old recovery code to fail after TOTP migration, got %d", st)
	}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID2,
		"code":  computeTestTOTP(t, secret2, curStep+1),
	}); st != http.StatusOK {
		t.Fatalf("expected new TOTP secret to succeed on login, got %d", st)
	}

	// 5. Regenerate recovery codes without changing TOTP secret
	if st, _ := owner.Do(http.MethodPost, "/api/cote/account/totp/recovery-codes", map[string]any{
		"current_password": "WrongPassword!",
	}); st != http.StatusForbidden {
		t.Fatalf("expected 403 on recovery-codes regen with wrong password, got %d", st)
	}
	regenSt, regenBody := owner.Do(http.MethodPost, "/api/cote/account/totp/recovery-codes", map[string]any{
		"current_password": "NewPassword123!",
	})
	if regenSt != http.StatusOK {
		t.Fatalf("recovery-codes regen failed: %d %v", regenSt, regenBody)
	}
	rawRec3, _ := regenBody["recovery_codes"].([]any)
	if len(rawRec3) != 8 {
		t.Fatalf("expected 8 regenerated recovery codes, got %d", len(rawRec3))
	}
	rec3Code, _ := rawRec3[0].(string)

	// Previous recovery code fails, regenerated recovery code succeeds
	_, pwBody3 := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "NewPassword123!",
	})
	mfaID3, _ := pwBody3["mfaId"].(string)
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID3,
		"code":  newRecCode,
	}); st != http.StatusUnauthorized {
		t.Fatalf("expected previous recovery code to fail after regen, got %d", st)
	}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID3,
		"code":  rec3Code,
	}); st != http.StatusOK {
		t.Fatalf("expected regenerated recovery code to succeed, got %d", st)
	}
}
