package main

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

// Browser sign-in for `cote console`. The console sends a challenge through
// the browser, a signed-in owner approves it and gets a single-use code, and
// only the console that holds the matching verifier can turn the code into a login.

const (
	defaultConsoleLoginTTLSec = 60
	maxPendingConsolePerUser  = 5
)

var consoleChallengeRE = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type consoleLogin struct {
	codeHash  string
	userID    string
	tokenKey  string
	challenge string
	expiresAt time.Time
}

var (
	consoleLoginMu sync.Mutex
	consoleLogins  []consoleLogin // oldest first
)

func consoleLoginTTL() time.Duration {
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv("COTE_CONSOLE_LOGIN_TTL_SEC"))); err == nil && n > 0 && n <= 600 {
		return time.Duration(n) * time.Second
	}
	return defaultConsoleLoginTTLSec * time.Second
}

// addConsoleLogin stores a login, dropping expired ones and the user's oldest above the cap.
func addConsoleLogin(l consoleLogin, now time.Time) {
	consoleLoginMu.Lock()
	defer consoleLoginMu.Unlock()
	mine := 0
	for _, o := range consoleLogins {
		if o.userID == l.userID && now.Before(o.expiresAt) {
			mine++
		}
	}
	kept := []consoleLogin{}
	for _, o := range consoleLogins {
		if !now.Before(o.expiresAt) {
			continue
		}
		if o.userID == l.userID && mine >= maxPendingConsolePerUser {
			mine--
			continue
		}
		kept = append(kept, o)
	}
	consoleLogins = append(kept, l)
}

// takeConsoleLogin removes and returns the login for a code. A code works once, right or wrong.
func takeConsoleLogin(code string) (consoleLogin, bool) {
	hash := []byte(sha256HexStr(code))
	consoleLoginMu.Lock()
	defer consoleLoginMu.Unlock()
	for i, l := range consoleLogins {
		if subtle.ConstantTimeCompare(hash, []byte(l.codeHash)) == 1 {
			consoleLogins = append(consoleLogins[:i:i], consoleLogins[i+1:]...)
			return l, true
		}
	}
	return consoleLogin{}, false
}

func registerConsoleLoginRoutes(e *core.ServeEvent) {
	// POST /api/cote/auth/console/approve (owner-only)
	e.Router.POST("/api/cote/auth/console/approve", func(re *core.RequestEvent) error {
		re.Response.Header().Set("Cache-Control", "no-store")
		if re.Auth == nil {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication_required"})
		}
		if re.Auth.Collection().Name != "users" {
			return re.JSON(http.StatusForbidden, map[string]any{"error": "owner_access_required"})
		}
		var body struct {
			Challenge string `json:"challenge"`
		}
		if err := re.BindBody(&body); err != nil || !consoleChallengeRE.MatchString(body.Challenge) {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_challenge"})
		}
		code, err := generateRandomToken()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "code_generate_failed"})
		}
		now := time.Now().UTC()
		addConsoleLogin(consoleLogin{
			codeHash:  sha256HexStr(code),
			userID:    re.Auth.Id,
			tokenKey:  re.Auth.TokenKey(),
			challenge: body.Challenge,
			expiresAt: now.Add(consoleLoginTTL()),
		}, now)
		writeAuditLog(re.App, "console.approve", re.Auth.Email(), re.Auth.Id, "approved a console sign-in")
		return re.JSON(http.StatusOK, map[string]any{"code": code})
	})

	// POST /api/cote/auth/console/redeem (public, single-use)
	e.Router.POST("/api/cote/auth/console/redeem", func(re *core.RequestEvent) error {
		re.Response.Header().Set("Cache-Control", "no-store")
		refused := func() error {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_or_expired_code"})
		}
		var body struct {
			Code     string `json:"code"`
			Verifier string `json:"verifier"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}
		login, ok := takeConsoleLogin(body.Code)
		if !ok || !time.Now().UTC().Before(login.expiresAt) {
			return refused()
		}
		sum := sha256.Sum256([]byte(body.Verifier))
		if subtle.ConstantTimeCompare([]byte(base64.RawURLEncoding.EncodeToString(sum[:])), []byte(login.challenge)) != 1 {
			return refused()
		}
		user, err := re.App.FindRecordById("users", login.userID)
		if err != nil || user.TokenKey() != login.tokenKey {
			return refused()
		}
		token, err := user.NewAuthToken()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "token_issue_failed"})
		}
		user.IgnoreEmailVisibility(true) // the console says who it signed in as
		writeAuditLog(re.App, "console.redeem", user.Email(), user.Id, "signed in a console")
		return re.JSON(http.StatusOK, map[string]any{"ok": true, "token": token, "record": user})
	})
}
