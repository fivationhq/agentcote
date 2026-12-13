package main

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/apis"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
	"rsc.io/qr"
)

const (
	recoveryAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	totpIssuer       = "AgentCote"
	maxMFAAttempts   = 5
)

var (
	base32NoPad   = base32.StdEncoding.WithPadding(base32.NoPadding)
	loopbackURLRe = regexp.MustCompile(`(?i)^http://(127\.0\.0\.1|localhost|\[::1\])(:\d+)?(/.*)?$`)
	loopbackAddr  = regexp.MustCompile(`(?i)^(127\.0\.0\.1|localhost|\[::1\]):\d+$`)

	mfaAttemptsMu sync.Mutex
	mfaAttempts   = map[string]int{}
)

// GenerateTOTPSecret generates 20 random bytes encoded as unpadded uppercase Base32 (32 chars).
func GenerateTOTPSecret() (string, error) {
	buf := make([]byte, 20)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base32NoPad.EncodeToString(buf), nil
}

func decodeTOTPSecret(secretB32 string) ([]byte, error) {
	cleaned := strings.ToUpper(strings.TrimSpace(secretB32))
	cleaned = strings.ReplaceAll(cleaned, " ", "")
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	cleaned = strings.TrimRight(cleaned, "=")
	if cleaned == "" {
		return nil, errors.New("empty totp secret")
	}
	raw, err := base32NoPad.DecodeString(cleaned)
	if err != nil {
		return nil, err
	}
	if len(raw) < 20 {
		return nil, errors.New("totp secret shorter than 20 bytes")
	}
	return raw, nil
}

// ComputeTOTP computes a 6-digit RFC 6238 SHA-1 TOTP code for the given 30s time step.
func ComputeTOTP(secretB32 string, step int64) (string, error) {
	key, err := decodeTOTPSecret(secretB32)
	if err != nil {
		return "", err
	}
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))

	mac := hmac.New(sha1.New, key)
	_, _ = mac.Write(msg[:])
	sum := mac.Sum(nil)

	offset := sum[len(sum)-1] & 0x0f
	binCode := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])

	otp := binCode % 1_000_000
	return fmt.Sprintf("%06d", otp), nil
}

func normalizeCode(code string) string {
	s := strings.TrimSpace(code)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	return s
}

// VerifyTOTP checks code against steps {cur-1, cur, cur+1} in constant time, rejecting replay (step <= lastUsedStep).
func VerifyTOTP(secretB32, code string, now time.Time, lastUsedStep int64) (int64, bool) {
	cand := normalizeCode(code)
	if len(cand) != 6 {
		return 0, false
	}
	cur := now.Unix() / 30
	for delta := int64(-1); delta <= 1; delta++ {
		step := cur + delta
		if lastUsedStep > 0 && step <= lastUsedStep {
			continue
		}
		expected, err := ComputeTOTP(secretB32, step)
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(cand), []byte(expected)) == 1 {
			return step, true
		}
	}
	return 0, false
}

// BuildOTPAuthURI constructs the standard otpauth:// URI for authenticator apps.
func BuildOTPAuthURI(issuer, account, secretB32 string) string {
	if strings.TrimSpace(issuer) == "" {
		issuer = totpIssuer
	}
	if strings.TrimSpace(account) == "" {
		account = "owner"
	}
	label := url.PathEscape(issuer) + ":" + url.PathEscape(account)
	return fmt.Sprintf(
		"otpauth://totp/%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=30",
		label,
		url.QueryEscape(strings.ToUpper(strings.TrimSpace(secretB32))),
		url.QueryEscape(issuer),
	)
}

// RenderQRSVGDataURL renders text as a crisp SVG QR code with a 4-module white quiet zone.
func RenderQRSVGDataURL(text string) (string, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", err
	}
	const quiet = 4
	n := code.Size + quiet*2
	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, n, n)
	fmt.Fprintf(&sb, `<rect width="%d" height="%d" fill="#FFFFFF"/>`, n, n)
	sb.WriteString(`<path fill="#1F2A37" d="`)
	for y := 0; y < code.Size; y++ {
		for x := 0; x < code.Size; x++ {
			if code.Black(x, y) {
				fmt.Fprintf(&sb, "M%d,%dh1v1h-1z", x+quiet, y+quiet)
			}
		}
	}
	sb.WriteString(`"/></svg>`)
	b64 := base64.StdEncoding.EncodeToString([]byte(sb.String()))
	return "data:image/svg+xml;base64," + b64, nil
}

func sha256HexStr(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func randomFromAlphabet(n int, alphabet string) (string, error) {
	out := make([]byte, n)
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	for i := 0; i < n; i++ {
		out[i] = alphabet[int(buf[i])%len(alphabet)]
	}
	return string(out), nil
}

// GenerateRecoveryCodes generates n recovery codes formatted XXXX-XXXX and their SHA-256 hex hashes.
func GenerateRecoveryCodes(n int) ([]string, []string, error) {
	plain := make([]string, 0, n)
	hashes := make([]string, 0, n)
	seen := make(map[string]bool, n)
	for len(plain) < n {
		raw, err := randomFromAlphabet(8, recoveryAlphabet)
		if err != nil {
			return nil, nil, err
		}
		if seen[raw] {
			continue
		}
		seen[raw] = true
		plain = append(plain, raw[:4]+"-"+raw[4:])
		hashes = append(hashes, sha256HexStr(raw))
	}
	return plain, hashes, nil
}

// ConsumeRecoveryCode checks candidate in constant time against hashes and removes the matched hash.
func ConsumeRecoveryCode(hashes []string, candidate string) ([]string, bool) {
	norm := strings.ToUpper(normalizeCode(candidate))
	if len(norm) == 0 {
		return hashes, false
	}
	candHash := sha256HexStr(norm)
	matchIdx := -1
	for i, h := range hashes {
		if subtle.ConstantTimeCompare([]byte(candHash), []byte(h)) == 1 {
			matchIdx = i
		}
	}
	if matchIdx < 0 {
		return hashes, false
	}
	remaining := make([]string, 0, len(hashes)-1)
	remaining = append(remaining, hashes[:matchIdx]...)
	remaining = append(remaining, hashes[matchIdx+1:]...)
	return remaining, true
}

func isLocalNoMFA(app core.App) bool {
	if os.Getenv("COTE_LOCAL_NO_MFA") != "1" && os.Getenv("HUB_LOCAL_NO_MFA") != "1" {
		return false
	}
	if os.Getenv("FLY_APP_NAME") != "" {
		return false
	}
	rawURL := os.Getenv("APP_URL")
	if rawURL == "" && app != nil {
		rawURL = app.Settings().Meta.AppURL
	}
	if rawURL == "" {
		rawURL = "http://127.0.0.1:8090"
	}
	if !loopbackURLRe.MatchString(strings.TrimSpace(rawURL)) {
		return false
	}
	args := os.Args[1:]
	for i := 0; i < len(args); i++ {
		arg := args[i]
		addr := ""
		if arg == "--http" && i+1 < len(args) {
			addr = strings.TrimSpace(args[i+1])
		} else if strings.HasPrefix(arg, "--http=") {
			addr = strings.TrimSpace(strings.TrimPrefix(arg, "--http="))
		}
		if addr != "" && !loopbackAddr.MatchString(addr) {
			return false
		}
	}
	return true
}

func isSMTPConfigured(app core.App) bool {
	s := app.Settings()
	return s.SMTP.Enabled && strings.TrimSpace(s.SMTP.Host) != ""
}

func findUnusedSetupToken(app core.App, rawToken string) (*core.Record, error) {
	hash := sha256HexStr(strings.TrimSpace(rawToken))
	records, err := app.FindRecordsByFilter(
		"setup_tokens",
		"token_hash = {:hash} && used = false",
		"",
		1,
		0,
		dbx.Params{"hash": hash},
	)
	if err != nil || len(records) == 0 {
		return nil, errors.New("invalid_token")
	}
	return records[0], nil
}

func registerTOTPRoutes(e *core.ServeEvent) {
	// GET /api/cote/setup/info
	e.Router.GET("/api/cote/setup/info", func(re *core.RequestEvent) error {
		token := strings.TrimSpace(re.Request.Header.Get("X-Setup-Token"))
		if token == "" {
			token = strings.TrimSpace(re.Request.URL.Query().Get("token"))
		}
		if token == "" {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_token"})
		}
		userCount, err := re.App.CountRecords("users")
		if err != nil || userCount > 0 {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "already_initialized"})
		}
		if _, err := findUnusedSetupToken(re.App, token); err != nil {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_token"})
		}

		localNoMFA := isLocalNoMFA(re.App)
		smtpCfg := isSMTPConfigured(re.App)
		defaultMethod := "totp"
		if localNoMFA {
			defaultMethod = "none"
		}
		return re.JSON(http.StatusOK, map[string]any{
			"ok":                 true,
			"local_no_mfa":       localNoMFA,
			"smtp_configured":    smtpCfg,
			"default_mfa_method": defaultMethod,
		})
	})

	// POST /api/cote/setup/totp-init
	e.Router.POST("/api/cote/setup/totp-init", func(re *core.RequestEvent) error {
		var body struct {
			Token string `json:"token"`
			Email string `json:"email"`
		}
		_ = re.BindBody(&body)

		token := strings.TrimSpace(re.Request.Header.Get("X-Setup-Token"))
		if token == "" {
			token = strings.TrimSpace(body.Token)
		}
		if token == "" {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_token"})
		}
		userCount, err := re.App.CountRecords("users")
		if err != nil || userCount > 0 {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "already_initialized"})
		}
		if _, err := findUnusedSetupToken(re.App, token); err != nil {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_token"})
		}

		secret, err := GenerateTOTPSecret()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "totp_init_failed"})
		}
		account := strings.TrimSpace(body.Email)
		if account == "" {
			account = "owner"
		}
		uri := BuildOTPAuthURI(totpIssuer, account, secret)
		qrURL, err := RenderQRSVGDataURL(uri)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "qr_render_failed"})
		}

		re.Response.Header().Set("Cache-Control", "no-store")
		return re.JSON(http.StatusOK, map[string]any{
			"secret":          secret,
			"otpauth_uri":     uri,
			"qr_svg_data_url": qrURL,
		})
	})

	// POST /api/cote/setup
	e.Router.POST("/api/cote/setup", func(re *core.RequestEvent) error {
		var body struct {
			Token      string   `json:"token"`
			Email      string   `json:"email"`
			Password   string   `json:"password"`
			Name       string   `json:"name"`
			Workspaces []string `json:"workspaces"`
			MFAMethod  string   `json:"mfa_method"`
			TOTPSecret string   `json:"totp_secret"`
			TOTPCode   string   `json:"totp_code"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}

		token := strings.TrimSpace(body.Token)
		email := strings.TrimSpace(body.Email)
		password := body.Password
		name := strings.TrimSpace(body.Name)
		mfaMethod := strings.ToLower(strings.TrimSpace(body.MFAMethod))
		totpSecret := strings.ToUpper(strings.TrimSpace(body.TOTPSecret))
		totpCode := strings.TrimSpace(body.TOTPCode)

		localNoMFA := isLocalNoMFA(re.App)
		useTOTP := !localNoMFA && (mfaMethod == "totp" || totpSecret != "")

		if !localNoMFA && !useTOTP && !isSMTPConfigured(re.App) {
			return re.JSON(http.StatusPreconditionFailed, map[string]any{"error": "smtp_required"})
		}
		if token == "" {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_token"})
		}
		if email == "" || password == "" {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "email_and_password_required"})
		}

		var matchedStep int64
		var recoveryPlain []string
		var recoveryHashes []string

		if useTOTP {
			if _, err := decodeTOTPSecret(totpSecret); err != nil {
				return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_totp_code"})
			}
			step, ok := VerifyTOTP(totpSecret, totpCode, time.Now(), 0)
			if !ok {
				return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_totp_code"})
			}
			matchedStep = step
			var err error
			recoveryPlain, recoveryHashes, err = GenerateRecoveryCodes(8)
			if err != nil {
				return re.JSON(http.StatusInternalServerError, map[string]any{"error": "recovery_gen_failed"})
			}
		}

		statusCode := http.StatusInternalServerError
		resp := map[string]any{"error": "setup_failed"}

		err := re.App.RunInTransaction(func(txApp core.App) error {
			userCount, err := txApp.CountRecords("users")
			if err != nil {
				return err
			}
			if userCount > 0 {
				statusCode = http.StatusForbidden
				resp = map[string]any{"error": "already_initialized"}
				return nil
			}

			tokRec, err := findUnusedSetupToken(txApp, token)
			if err != nil {
				statusCode = http.StatusForbidden
				resp = map[string]any{"error": "invalid_token"}
				return nil
			}

			usersCol, err := txApp.FindCollectionByNameOrId("users")
			if err != nil {
				return err
			}
			user := core.NewRecord(usersCol)
			user.Set("email", email)
			if name == "" {
				name = "Owner"
			}
			user.Set("name", name)
			user.Set("verified", true)
			user.SetPassword(password)
			if err := txApp.Save(user); err != nil {
				return err
			}

			if useTOTP {
				totpCol, err := txApp.FindCollectionByNameOrId("totp_secrets")
				if err != nil {
					return err
				}
				totpRec := core.NewRecord(totpCol)
				totpRec.Set("user", user.Id)
				totpRec.Set("secret", totpSecret)
				totpRec.Set("last_used_step", matchedStep)
				totpRec.Set("recovery_hashes", recoveryHashes)
				if err := txApp.Save(totpRec); err != nil {
					return err
				}
			}

			tokRec.Set("used", true)
			if err := txApp.Save(tokRec); err != nil {
				return err
			}

			workspacesCreated := 0
			if len(body.Workspaces) > 0 {
				palette := []string{"#2563eb", "#16a34a", "#9333ea", "#ea580c", "#0891b2", "#db2777"}
				wsCol, err := txApp.FindCollectionByNameOrId("workspaces")
				if err != nil {
					return err
				}
				seenNames := map[string]bool{}
				for _, rawWS := range body.Workspaces {
					if workspacesCreated >= 20 {
						break
					}
					wsName := strings.TrimSpace(rawWS)
					if len(wsName) > 100 {
						wsName = wsName[:100]
					}
					if wsName == "" {
						continue
					}
					lower := strings.ToLower(wsName)
					if seenNames[lower] {
						continue
					}
					seenNames[lower] = true

					ws := core.NewRecord(wsCol)
					ws.Set("name", wsName)
					ws.Set("color", palette[workspacesCreated%len(palette)])
					ws.Set("status_interval_min", 5)
					if err := txApp.Save(ws); err != nil {
						return err
					}
					workspacesCreated++
				}
			}

			statusCode = http.StatusOK
			if localNoMFA {
				resp = map[string]any{
					"ok":                 true,
					"user_id":            user.Id,
					"mfa_required":       false,
					"mfa_method":         "none",
					"workspaces_created": workspacesCreated,
					"message":            "Owner created (localhost password-only mode). Sign in with your email and password.",
				}
			} else if useTOTP {
				resp = map[string]any{
					"ok":                 true,
					"user_id":            user.Id,
					"mfa_required":       true,
					"mfa_method":         "totp",
					"recovery_codes":     recoveryPlain,
					"workspaces_created": workspacesCreated,
					"message":            "Owner created with Authenticator TOTP MFA. Save your 8 one-time recovery codes.",
				}
			} else {
				resp = map[string]any{
					"ok":                 true,
					"user_id":            user.Id,
					"mfa_required":       true,
					"mfa_method":         "email_otp",
					"workspaces_created": workspacesCreated,
					"message":            "Owner created. MFA (password + email OTP) is required at first login.",
				}
			}
			return nil
		})
		if err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "setup_failed", "detail": err.Error()})
		}

		if useTOTP {
			re.Response.Header().Set("Cache-Control", "no-store")
		}
		return re.JSON(statusCode, resp)
	})

	// GET /api/cote/auth/mfa-methods
	e.Router.GET("/api/cote/auth/mfa-methods", func(re *core.RequestEvent) error {
		totpCount, _ := re.App.CountRecords("totp_secrets")
		return re.JSON(http.StatusOK, map[string]any{
			"totp":         totpCount > 0,
			"email_otp":    isSMTPConfigured(re.App),
			"local_no_mfa": isLocalNoMFA(re.App),
		})
	})

	// POST /api/cote/auth/totp
	e.Router.POST("/api/cote/auth/totp", func(re *core.RequestEvent) error {
		var body struct {
			MFAID string `json:"mfaId"`
			Code  string `json:"code"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}

		mfaID := strings.TrimSpace(body.MFAID)
		code := strings.TrimSpace(body.Code)
		if mfaID == "" || code == "" {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_or_expired_mfa"})
		}

		mfaAttemptsMu.Lock()
		if mfaAttempts[mfaID] >= maxMFAAttempts {
			mfaAttemptsMu.Unlock()
			return re.JSON(http.StatusTooManyRequests, map[string]any{"error": "mfa_locked"})
		}
		mfaAttemptsMu.Unlock()

		usersCol, err := re.App.FindCollectionByNameOrId("users")
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "users_collection_error"})
		}

		mfa, err := re.App.FindMFAById(mfaID)
		if err != nil ||
			mfa.HasExpired(usersCol.MFA.DurationTime()) ||
			mfa.CollectionRef() != usersCol.Id ||
			mfa.Method() == "totp" {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_or_expired_mfa"})
		}

		user, err := re.App.FindRecordById(usersCol, mfa.RecordRef())
		if err != nil {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_or_expired_mfa"})
		}

		totpRecords, err := re.App.FindRecordsByFilter(
			"totp_secrets",
			"user = {:uid}",
			"",
			1,
			0,
			dbx.Params{"uid": user.Id},
		)
		if err != nil || len(totpRecords) == 0 {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "totp_not_configured"})
		}
		totpRec := totpRecords[0]
		secret := totpRec.GetString("secret")
		lastUsedStep := int64(totpRec.GetFloat("last_used_step"))

		var recoveryHashes []string
		if raw := totpRec.GetString("recovery_hashes"); raw != "" {
			_ = json.Unmarshal([]byte(raw), &recoveryHashes)
		}

		var meta map[string]any
		matched := false

		if step, ok := VerifyTOTP(secret, code, time.Now(), lastUsedStep); ok {
			totpRec.Set("last_used_step", step)
			if err := re.App.Save(totpRec); err != nil {
				return re.JSON(http.StatusInternalServerError, map[string]any{"error": "totp_save_failed"})
			}
			matched = true
		} else if remaining, ok := ConsumeRecoveryCode(recoveryHashes, code); ok {
			totpRec.Set("recovery_hashes", remaining)
			if err := re.App.Save(totpRec); err != nil {
				return re.JSON(http.StatusInternalServerError, map[string]any{"error": "recovery_save_failed"})
			}
			meta = map[string]any{
				"recovery_used":            true,
				"recovery_codes_remaining": len(remaining),
			}
			matched = true
		}

		if !matched {
			mfaAttemptsMu.Lock()
			mfaAttempts[mfaID]++
			count := mfaAttempts[mfaID]
			mfaAttemptsMu.Unlock()

			if count >= maxMFAAttempts {
				_ = re.App.Delete(mfa)
				return re.JSON(http.StatusTooManyRequests, map[string]any{"error": "mfa_locked"})
			}
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_totp_code"})
		}

		mfaAttemptsMu.Lock()
		delete(mfaAttempts, mfaID)
		mfaAttemptsMu.Unlock()

		q := re.Request.URL.Query()
		q.Set("mfaId", mfaID)
		re.Request.URL.RawQuery = q.Encode()

		return apis.RecordAuthResponse(re, user, "totp", meta)
	})

	requireOwner := func(re *core.RequestEvent) (*core.Record, error) {
		if re.Auth == nil {
			_ = re.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication_required"})
			return nil, errors.New("unauthenticated")
		}
		if re.Auth.Collection().Name != "users" {
			_ = re.JSON(http.StatusForbidden, map[string]any{"error": "owner_access_required"})
			return nil, errors.New("forbidden")
		}
		return re.Auth, nil
	}

	// 6. GET /api/cote/account (owner-only)
	e.Router.GET("/api/cote/account", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		settings := re.App.Settings()
		smtpConfigured := settings.SMTP.Enabled && strings.TrimSpace(settings.SMTP.Host) != ""
		localNoMFA := isLocalNoMFA(re.App)

		totpEnabled := false
		recoveryRemaining := 0
		if recs, err := re.App.FindRecordsByFilter("totp_secrets", "user = {:uid}", "", 1, 0, dbx.Params{"uid": user.Id}); err == nil && len(recs) > 0 {
			totpEnabled = true
			var hashes []string
			if raw := recs[0].GetString("recovery_hashes"); raw != "" {
				_ = json.Unmarshal([]byte(raw), &hashes)
			}
			recoveryRemaining = len(hashes)
		}

		return re.JSON(http.StatusOK, map[string]any{
			"email":                    user.Email(),
			"name":                     user.GetString("name"),
			"totp_enabled":             totpEnabled,
			"recovery_codes_remaining": recoveryRemaining,
			"smtp_configured":          smtpConfigured,
			"local_no_mfa":             localNoMFA,
		})
	})

	// 7. POST /api/cote/account/password (owner-only)
	e.Router.POST("/api/cote/account/password", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		var body struct {
			CurrentPassword    string `json:"current_password"`
			NewPassword        string `json:"new_password"`
			NewPasswordConfirm string `json:"new_password_confirm"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}
		if !user.ValidatePassword(body.CurrentPassword) {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_current_password"})
		}
		if len(body.NewPassword) < 8 {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "password_too_short"})
		}
		if body.NewPassword != body.NewPasswordConfirm {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "password_mismatch"})
		}

		user.SetPassword(body.NewPassword)
		if err := re.App.Save(user); err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "password_save_failed"})
		}
		freshToken, err := user.NewAuthToken()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "token_issue_failed"})
		}

		return re.JSON(http.StatusOK, map[string]any{
			"ok":      true,
			"token":   freshToken,
			"record":  user,
			"message": "Password updated. Other sessions have been signed out.",
		})
	})

	// 8. POST /api/cote/account/totp/init (owner-only)
	e.Router.POST("/api/cote/account/totp/init", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		var body struct {
			CurrentPassword string `json:"current_password"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}
		if !user.ValidatePassword(body.CurrentPassword) {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_current_password"})
		}

		secret, err := GenerateTOTPSecret()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "totp_generate_failed"})
		}
		account := strings.TrimSpace(user.Email())
		if account == "" {
			account = "owner"
		}
		uri := BuildOTPAuthURI(totpIssuer, account, secret)
		qrURL, err := RenderQRSVGDataURL(uri)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "qr_render_failed"})
		}

		return re.JSON(http.StatusOK, map[string]any{
			"secret":          secret,
			"otpauth_uri":     uri,
			"qr_svg_data_url": qrURL,
		})
	})

	// 9. POST /api/cote/account/totp/confirm (owner-only)
	e.Router.POST("/api/cote/account/totp/confirm", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		var body struct {
			CurrentPassword string `json:"current_password"`
			TOTPSecret      string `json:"totp_secret"`
			TOTPCode        string `json:"totp_code"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}
		if !user.ValidatePassword(body.CurrentPassword) {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_current_password"})
		}
		if _, err := decodeTOTPSecret(body.TOTPSecret); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_totp_secret"})
		}
		matchedStep, ok := VerifyTOTP(body.TOTPSecret, body.TOTPCode, time.Now(), 0)
		if !ok {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_totp_code"})
		}

		plainCodes, hashes, err := GenerateRecoveryCodes(8)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "recovery_generate_failed"})
		}

		cleanedSecret := strings.TrimRight(strings.ReplaceAll(strings.ReplaceAll(strings.ToUpper(strings.TrimSpace(body.TOTPSecret)), " ", ""), "-", ""), "=")

		if err := re.App.RunInTransaction(func(txApp core.App) error {
			recs, err := txApp.FindRecordsByFilter("totp_secrets", "user = {:uid}", "", 1, 0, dbx.Params{"uid": user.Id})
			if err != nil {
				return err
			}
			var rec *core.Record
			if len(recs) > 0 {
				rec = recs[0]
			} else {
				col, err := txApp.FindCollectionByNameOrId("totp_secrets")
				if err != nil {
					return err
				}
				rec = core.NewRecord(col)
				rec.Set("user", user.Id)
			}
			rec.Set("secret", cleanedSecret)
			rec.Set("last_used_step", matchedStep)
			rec.Set("recovery_hashes", hashes)
			return txApp.Save(rec)
		}); err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "totp_save_failed"})
		}

		return re.JSON(http.StatusOK, map[string]any{
			"ok":                       true,
			"recovery_codes":           plainCodes,
			"recovery_codes_remaining": len(plainCodes),
			"message":                  "Authenticator updated. Save your new recovery codes — previous codes are invalidated.",
		})
	})

	// 10. POST /api/cote/account/totp/recovery-codes (owner-only)
	e.Router.POST("/api/cote/account/totp/recovery-codes", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		var body struct {
			CurrentPassword string `json:"current_password"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}
		if !user.ValidatePassword(body.CurrentPassword) {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "invalid_current_password"})
		}

		recs, err := re.App.FindRecordsByFilter("totp_secrets", "user = {:uid}", "", 1, 0, dbx.Params{"uid": user.Id})
		if err != nil || len(recs) == 0 {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "totp_not_enabled"})
		}

		plainCodes, hashes, err := GenerateRecoveryCodes(8)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "recovery_generate_failed"})
		}

		recs[0].Set("recovery_hashes", hashes)
		if err := re.App.Save(recs[0]); err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "recovery_save_failed"})
		}

		return re.JSON(http.StatusOK, map[string]any{
			"ok":                       true,
			"recovery_codes":           plainCodes,
			"recovery_codes_remaining": len(plainCodes),
			"message":                  "New recovery codes generated. Previous recovery codes are invalidated.",
		})
	})

	// 11. POST /api/cote/account/sessions/revoke-others (owner-only)
	e.Router.POST("/api/cote/account/sessions/revoke-others", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		user.RefreshTokenKey()
		if err := re.App.Save(user); err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "revoke_sessions_failed"})
		}

		revokePendingQRForUser(user.Id)

		freshToken, err := user.NewAuthToken()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "token_issue_failed"})
		}

		writeAuditLog(re.App, "account.revoke_others", user.Email(), user.Id, "Signed out all other devices.")

		return re.JSON(http.StatusOK, map[string]any{
			"ok":      true,
			"token":   freshToken,
			"record":  user,
			"message": "Signed out all other devices.",
		})
	})
}

func clipAuditStr(s string, maxLen int) string {
	s = strings.TrimSpace(s)
	if len(s) > maxLen {
		return s[:maxLen]
	}
	return s
}

func writeAuditLog(app core.App, action, actor, target, detail string) {
	if app == nil {
		return
	}
	act := clipAuditStr(action, 60)
	if act == "" {
		return
	}
	col, err := app.FindCollectionByNameOrId("audit_logs")
	if err != nil || col == nil {
		return
	}
	rec := core.NewRecord(col)
	rec.Set("action", act)
	rec.Set("actor", clipAuditStr(actor, 100))
	rec.Set("target", clipAuditStr(target, 120))
	rec.Set("detail", clipAuditStr(detail, 300))
	rec.Set("at", time.Now().UTC())
	_ = app.Save(rec)
}
