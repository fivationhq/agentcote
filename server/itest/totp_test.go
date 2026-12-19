package itest

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func computeTestTOTP(t *testing.T, secretB32 string, step int64) string {
	t.Helper()
	key, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(strings.TrimSpace(secretB32)))
	if err != nil {
		t.Fatalf("decode totp secret: %v", err)
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		(uint32(sum[offset+3]))
	return fmt.Sprintf("%06d", bin%1_000_000)
}

func TestTOTPZeroSMTPSetupLoginRecoveryAndLockout(t *testing.T) {
	// Start hub with ZERO SMTP configured!
	hub := startHubWithEnv(t, map[string]string{
		"SMTP_HOST": "",
		"SMTP_PORT": "",
		"SMTP_USER": "",
		"SMTP_PASS": "",
		"SMTP_FROM": "",
	})

	token := extractSetupToken(t, hub)

	// 1. GET /api/cote/setup/info -> default_mfa_method == "totp", smtp_configured == false
	infoSt, infoBody := hub.Anon.DoWithHeaders(http.MethodGet, "/api/cote/setup/info", nil, map[string]string{
		"X-Setup-Token": token,
	})
	if infoSt != http.StatusOK {
		t.Fatalf("setup/info failed: %d %v", infoSt, infoBody)
	}
	if infoBody["default_mfa_method"] != "totp" || infoBody["smtp_configured"] != false || infoBody["local_no_mfa"] != false {
		t.Fatalf("unexpected setup/info response: %v", infoBody)
	}

	// 2. POST /api/cote/setup/totp-init -> secret + otpauth_uri + qr_svg_data_url
	initSt, initBody := hub.Anon.DoWithHeaders(http.MethodPost, "/api/cote/setup/totp-init", map[string]any{
		"email": "owner@example.com",
	}, map[string]string{
		"X-Setup-Token": token,
	})
	if initSt != http.StatusOK {
		t.Fatalf("setup/totp-init failed: %d %v", initSt, initBody)
	}
	secret, _ := initBody["secret"].(string)
	otpURI, _ := initBody["otpauth_uri"].(string)
	qrDataURL, _ := initBody["qr_svg_data_url"].(string)
	if len(secret) != 32 || !strings.HasPrefix(otpURI, "otpauth://totp/AgentCote:") || !strings.HasPrefix(qrDataURL, "data:image/svg+xml;base64,") {
		t.Fatalf("unexpected totp-init payload: %v", initBody)
	}

	// 3. Bad TOTP code on POST /api/cote/setup -> 400 invalid_totp_code AND preserves setup token
	badSt, badBody := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
		"token":       token,
		"email":       "owner@example.com",
		"password":    "StrongPassword123!",
		"name":        "Demo Owner",
		"mfa_method":  "totp",
		"totp_secret": secret,
		"totp_code":   "000000",
	})
	if badSt != http.StatusBadRequest || badBody["error"] != "invalid_totp_code" {
		t.Fatalf("expected 400 invalid_totp_code, got %d %v", badSt, badBody)
	}
	// Verify setup token still valid after bad TOTP attempt
	infoSt2, _ := hub.Anon.DoWithHeaders(http.MethodGet, "/api/cote/setup/info", nil, map[string]string{
		"X-Setup-Token": token,
	})
	if infoSt2 != http.StatusOK {
		t.Fatalf("setup token should still be valid after bad TOTP code, got %d", infoSt2)
	}

	// 4. Valid TOTP code (login uses curStep+1: both codes stay valid if a 30-second mark passes meanwhile) -> 200 + 8 recovery codes
	curStep := time.Now().Unix() / 30
	setupCode := computeTestTOTP(t, secret, curStep)

	okSt, okBody := hub.Anon.Do(http.MethodPost, "/api/cote/setup", map[string]any{
		"token":       token,
		"email":       "owner@example.com",
		"password":    "StrongPassword123!",
		"name":        "Demo Owner",
		"workspaces":  []string{"Personal", "Acme"},
		"mfa_method":  "totp",
		"totp_secret": secret,
		"totp_code":   setupCode,
	})
	if okSt != http.StatusOK {
		t.Fatalf("expected 200 from TOTP setup without SMTP, got %d %v", okSt, okBody)
	}
	if okBody["mfa_required"] != true || okBody["mfa_method"] != "totp" || okBody["workspaces_created"] != float64(2) {
		t.Fatalf("unexpected TOTP setup response: %v", okBody)
	}
	rawCodes, _ := okBody["recovery_codes"].([]any)
	if len(rawCodes) != 8 {
		t.Fatalf("expected 8 recovery_codes, got %d (%v)", len(rawCodes), okBody)
	}
	recovery0, _ := rawCodes[0].(string)
	recovery1, _ := rawCodes[1].(string)

	// Setup token is now consumed
	infoSt3, _ := hub.Anon.DoWithHeaders(http.MethodGet, "/api/cote/setup/info", nil, map[string]string{
		"X-Setup-Token": token,
	})
	if infoSt3 != http.StatusForbidden {
		t.Fatalf("expected 403 from setup/info after setup, got %d", infoSt3)
	}

	// 5. GET /api/cote/auth/mfa-methods -> totp: true, email_otp: false
	methSt, methBody := hub.Anon.Do(http.MethodGet, "/api/cote/auth/mfa-methods", nil)
	if methSt != http.StatusOK || methBody["totp"] != true || methBody["email_otp"] != false {
		t.Fatalf("unexpected mfa-methods response: %d %v", methSt, methBody)
	}

	// 6. Login with password -> 401 { mfaId } -> POST /api/cote/auth/totp with curStep+1 -> 200 { token }
	pwSt, pwBody := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "StrongPassword123!",
	})
	if pwSt != http.StatusUnauthorized {
		t.Fatalf("expected 401 MFA challenge on password login, got %d %v", pwSt, pwBody)
	}
	mfaID1, _ := pwBody["mfaId"].(string)
	if mfaID1 == "" {
		t.Fatalf("missing mfaId: %v", pwBody)
	}

	loginCode := computeTestTOTP(t, secret, curStep+1)
	totpSt, totpBody := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID1,
		"code":  loginCode,
	})
	if totpSt != http.StatusOK {
		t.Fatalf("expected 200 from /api/cote/auth/totp, got %d %v", totpSt, totpBody)
	}
	jwt, _ := totpBody["token"].(string)
	if jwt == "" {
		t.Fatalf("empty JWT from TOTP auth: %v", totpBody)
	}
	ownerClient := newClient(hub.URL, jwt)
	statusSt, statusBody := ownerClient.Do(http.MethodGet, "/api/cote/status", nil)
	if statusSt != http.StatusOK {
		t.Fatalf("JWT from TOTP auth failed /api/cote/status: %d %v", statusSt, statusBody)
	}
	if statusBody["totp_configured"] != true || statusBody["mfa_mode"] != "mfa_totp" {
		t.Fatalf("expected totp_configured=true and mfa_mode=mfa_totp in /api/cote/status, got: %v", statusBody)
	}
	authModeOK := false
	if checks, ok := statusBody["checks"].([]any); ok {
		for _, item := range checks {
			if m, ok := item.(map[string]any); ok && m["id"] == "auth_mode" {
				if m["ok"] == true && strings.Contains(m["detail"].(string), "Authenticator TOTP") {
					authModeOK = true
				}
			}
		}
	}
	if !authModeOK {
		t.Fatalf("expected auth_mode check ok=true with Authenticator TOTP detail, got checks=%v", statusBody["checks"])
	}

	// 7. Replaying the same 6-digit TOTP code in the same step fails (401)
	_, pwBody2 := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "StrongPassword123!",
	})
	mfaID2, _ := pwBody2["mfaId"].(string)
	replaySt, replayBody := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID2,
		"code":  loginCode,
	})
	if replaySt != http.StatusUnauthorized {
		t.Fatalf("expected 401 on replayed TOTP code, got %d %v", replaySt, replayBody)
	}

	// 8. Login with recovery code #1 -> 200 with meta.recovery_used==true, recovery_codes_remaining==7
	recSt, recBody := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID2,
		"code":  recovery0,
	})
	if recSt != http.StatusOK {
		t.Fatalf("expected 200 using recovery code, got %d %v", recSt, recBody)
	}
	meta, _ := recBody["meta"].(map[string]any)
	if meta["recovery_used"] != true || meta["recovery_codes_remaining"] != float64(7) {
		t.Fatalf("unexpected recovery meta: %v", meta)
	}

	// Reusing recovery code #1 fails (401)
	_, pwBody3 := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "StrongPassword123!",
	})
	mfaID3, _ := pwBody3["mfaId"].(string)
	recReplaySt, recReplayBody := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID3,
		"code":  recovery0,
	})
	if recReplaySt != http.StatusUnauthorized {
		t.Fatalf("expected 401 reusing consumed recovery code, got %d %v", recReplaySt, recReplayBody)
	}

	// 9. 5 wrong attempts on a fresh mfaId -> 5th returns 429 mfa_locked and invalidates mfaId
	_, pwBody4 := hub.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": "owner@example.com",
		"password": "StrongPassword123!",
	})
	mfaID4, _ := pwBody4["mfaId"].(string)
	for i := 1; i <= 4; i++ {
		st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
			"mfaId": mfaID4,
			"code":  "999999",
		})
		if st != http.StatusUnauthorized {
			t.Fatalf("attempt %d expected 401, got %d", i, st)
		}
	}
	lockSt, lockBody := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID4,
		"code":  "999999",
	})
	if lockSt != http.StatusTooManyRequests || lockBody["error"] != "mfa_locked" {
		t.Fatalf("5th attempt expected 429 mfa_locked, got %d %v", lockSt, lockBody)
	}
	// Even a valid recovery code on the locked mfaId must fail
	afterLockSt, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/totp", map[string]any{
		"mfaId": mfaID4,
		"code":  recovery1,
	})
	if afterLockSt == http.StatusOK {
		t.Fatalf("locked mfaId must not succeed even with valid recovery code")
	}
}
