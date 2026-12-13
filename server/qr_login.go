package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

const (
	defaultQRLoginTTLSec = 90
	maxPendingQRPerUser  = 5
	maxQRCodeFailures    = 5
	qrTerminalRetention  = 5 * time.Minute
)

type qrLoginSession struct {
	ID                 string
	UserID             string
	TokenKey           string
	TokenHash          string
	CodeHash           string
	Status             string // "pending" | "used" | "revoked" | "expired"
	ExpiresAt          time.Time
	CreatedAt          time.Time
	EndedAt            time.Time
	FailedCodeAttempts int
}

var (
	qrLoginMu       sync.Mutex
	qrLoginSessions = map[string]*qrLoginSession{}
)

func qrLoginTTL() time.Duration {
	if raw := strings.TrimSpace(os.Getenv("COTE_QR_LOGIN_TTL_SEC")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n > 0 && n <= 600 {
			return time.Duration(n) * time.Second
		}
	}
	return defaultQRLoginTTLSec * time.Second
}

func pruneExpiredQRLocked(now time.Time) {
	for id, sess := range qrLoginSessions {
		if sess.Status == "pending" && !now.Before(sess.ExpiresAt) {
			sess.Status = "expired"
			sess.TokenHash = ""
			sess.CodeHash = ""
			sess.EndedAt = now
		}
		if sess.Status != "pending" {
			ref := sess.EndedAt
			if ref.IsZero() {
				ref = sess.ExpiresAt
			}
			if now.Sub(ref) > qrTerminalRetention {
				delete(qrLoginSessions, id)
			}
		}
	}
}

func resolveBaseURL(re *core.RequestEvent) string {
	if raw := strings.TrimSpace(os.Getenv("APP_URL")); raw != "" {
		return strings.TrimRight(raw, "/")
	}
	proto := "http"
	if fwd := strings.TrimSpace(re.Request.Header.Get("X-Forwarded-Proto")); fwd != "" {
		first := strings.ToLower(strings.TrimSpace(strings.Split(fwd, ",")[0]))
		if first == "http" || first == "https" {
			proto = first
		}
	} else if re.Request.TLS != nil {
		proto = "https"
	}
	host := strings.TrimSpace(re.Request.Host)
	if host == "" {
		host = "127.0.0.1:8090"
	}
	return proto + "://" + host
}

func generateRandomHex(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func generateRandomToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func revokePendingQRForUser(userID string) int {
	now := time.Now().UTC()
	revoked := 0
	qrLoginMu.Lock()
	pruneExpiredQRLocked(now)
	for _, sess := range qrLoginSessions {
		if sess.UserID == userID && sess.Status == "pending" {
			sess.Status = "revoked"
			sess.TokenHash = ""
			sess.CodeHash = ""
			sess.EndedAt = now
			revoked++
		}
	}
	qrLoginMu.Unlock()
	return revoked
}

func registerQRLoginRoutes(e *core.ServeEvent) {
	requireOwner := func(re *core.RequestEvent) (*core.Record, error) {
		if re.Auth == nil {
			_ = re.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication_required"})
			return nil, http.ErrNoCookie
		}
		if re.Auth.Collection().Name != "users" {
			_ = re.JSON(http.StatusForbidden, map[string]any{"error": "owner_access_required"})
			return nil, http.ErrNoCookie
		}
		return re.Auth, nil
	}

	// POST /api/cote/auth/qr/create (owner-only)
	e.Router.POST("/api/cote/auth/qr/create", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		id, err := generateRandomHex(8)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "qr_generate_failed"})
		}
		token, err := generateRandomToken()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "qr_generate_failed"})
		}
		rawCode, err := randomFromAlphabet(8, recoveryAlphabet)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "qr_generate_failed"})
		}
		formattedCode := rawCode[:4] + "-" + rawCode[4:]

		loginURL := resolveBaseURL(re) + "/#/login?qr=" + token
		qrDataURL, err := RenderQRSVGDataURL(loginURL)
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "qr_render_failed"})
		}

		now := time.Now().UTC()
		ttl := qrLoginTTL()
		expiresAt := now.Add(ttl)

		sess := &qrLoginSession{
			ID:        id,
			UserID:    user.Id,
			TokenKey:  user.TokenKey(),
			TokenHash: sha256HexStr(token),
			CodeHash:  sha256HexStr(rawCode),
			Status:    "pending",
			ExpiresAt: expiresAt,
			CreatedAt: now,
		}

		qrLoginMu.Lock()
		pruneExpiredQRLocked(now)
		// Cap pending sessions per user, evicting oldest if needed.
		var pendingForUser []*qrLoginSession
		for _, s := range qrLoginSessions {
			if s.UserID == user.Id && s.Status == "pending" {
				pendingForUser = append(pendingForUser, s)
			}
		}
		for len(pendingForUser) >= maxPendingQRPerUser {
			oldestIdx := 0
			for i := 1; i < len(pendingForUser); i++ {
				if pendingForUser[i].CreatedAt.Before(pendingForUser[oldestIdx].CreatedAt) {
					oldestIdx = i
				}
			}
			oldest := pendingForUser[oldestIdx]
			oldest.Status = "revoked"
			oldest.TokenHash = ""
			oldest.CodeHash = ""
			oldest.EndedAt = now
			pendingForUser = append(pendingForUser[:oldestIdx], pendingForUser[oldestIdx+1:]...)
		}
		qrLoginSessions[id] = sess
		qrLoginMu.Unlock()

		writeAuditLog(re.App, "qr.create", user.Email(), id, "created QR login session")

		return re.JSON(http.StatusOK, map[string]any{
			"id":              id,
			"code":            formattedCode,
			"login_url":       loginURL,
			"qr_svg_data_url": qrDataURL,
			"expires_at":      expiresAt.Format(time.RFC3339),
			"ttl_sec":         int(ttl.Seconds()),
		})
	})

	// GET /api/cote/auth/qr/status?id=<id> (owner-only)
	e.Router.GET("/api/cote/auth/qr/status", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		id := strings.TrimSpace(re.Request.URL.Query().Get("id"))
		if id == "" {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "id_required"})
		}

		now := time.Now().UTC()
		qrLoginMu.Lock()
		pruneExpiredQRLocked(now)
		sess, ok := qrLoginSessions[id]
		if !ok || sess.UserID != user.Id {
			qrLoginMu.Unlock()
			return re.JSON(http.StatusNotFound, map[string]any{"error": "not_found"})
		}
		status := sess.Status
		expiresAt := sess.ExpiresAt
		qrLoginMu.Unlock()

		return re.JSON(http.StatusOK, map[string]any{
			"id":         id,
			"status":     status,
			"expires_at": expiresAt.Format(time.RFC3339),
		})
	})

	// POST /api/cote/auth/qr/revoke (owner-only)
	e.Router.POST("/api/cote/auth/qr/revoke", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		var body struct {
			ID string `json:"id"`
		}
		_ = re.BindBody(&body)
		targetID := strings.TrimSpace(body.ID)

		now := time.Now().UTC()
		revoked := 0
		qrLoginMu.Lock()
		pruneExpiredQRLocked(now)
		if targetID != "" {
			if sess, ok := qrLoginSessions[targetID]; ok && sess.UserID == user.Id && sess.Status == "pending" {
				sess.Status = "revoked"
				sess.TokenHash = ""
				sess.CodeHash = ""
				sess.EndedAt = now
				revoked = 1
			}
		} else {
			for _, sess := range qrLoginSessions {
				if sess.UserID == user.Id && sess.Status == "pending" {
					sess.Status = "revoked"
					sess.TokenHash = ""
					sess.CodeHash = ""
					sess.EndedAt = now
					revoked++
				}
			}
		}
		qrLoginMu.Unlock()

		auditTarget := targetID
		if auditTarget == "" {
			auditTarget = "all"
		}
		writeAuditLog(re.App, "qr.revoke", user.Email(), auditTarget, fmt.Sprintf("revoked=%d", revoked))

		return re.JSON(http.StatusOK, map[string]any{
			"ok":      true,
			"revoked": revoked,
		})
	})

	// POST /api/cote/auth/qr/redeem (public, single-use)
	e.Router.POST("/api/cote/auth/qr/redeem", func(re *core.RequestEvent) error {
		re.Response.Header().Set("Cache-Control", "no-store")

		var body struct {
			Token string `json:"token"`
			Code  string `json:"code"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}

		tok := strings.TrimSpace(body.Token)
		rawCode := strings.ToUpper(normalizeCode(body.Code))
		if tok == "" && rawCode == "" {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "token_or_code_required"})
		}

		now := time.Now().UTC()
		var matchedUserID string
		var matchedTokenKey string
		lockedOut := false

		qrLoginMu.Lock()
		pruneExpiredQRLocked(now)

		if tok != "" {
			candHash := sha256HexStr(tok)
			var matched *qrLoginSession
			for _, sess := range qrLoginSessions {
				if sess.Status != "pending" || sess.TokenHash == "" {
					continue
				}
				if subtle.ConstantTimeCompare([]byte(candHash), []byte(sess.TokenHash)) == 1 {
					matched = sess
				}
			}
			if matched != nil {
				matched.Status = "used"
				matched.TokenHash = ""
				matched.CodeHash = ""
				matched.EndedAt = now
				matchedUserID = matched.UserID
				matchedTokenKey = matched.TokenKey
			}
		} else {
			candHash := sha256HexStr(rawCode)
			var matched *qrLoginSession
			for _, sess := range qrLoginSessions {
				if sess.Status != "pending" || sess.CodeHash == "" {
					continue
				}
				if subtle.ConstantTimeCompare([]byte(candHash), []byte(sess.CodeHash)) == 1 {
					matched = sess
				}
			}
			if matched != nil {
				matched.Status = "used"
				matched.TokenHash = ""
				matched.CodeHash = ""
				matched.EndedAt = now
				matchedUserID = matched.UserID
				matchedTokenKey = matched.TokenKey
			} else {
				// Increment failed attempts on all active pending sessions; lock out at threshold.
				for _, sess := range qrLoginSessions {
					if sess.Status != "pending" {
						continue
					}
					sess.FailedCodeAttempts++
					if sess.FailedCodeAttempts >= maxQRCodeFailures {
						lockedOut = true
					}
				}
				if lockedOut {
					for _, sess := range qrLoginSessions {
						if sess.Status == "pending" {
							sess.Status = "revoked"
							sess.TokenHash = ""
							sess.CodeHash = ""
							sess.EndedAt = now
						}
					}
				}
			}
		}
		qrLoginMu.Unlock()

		if lockedOut {
			return re.JSON(http.StatusTooManyRequests, map[string]any{"error": "qr_code_locked"})
		}
		if matchedUserID == "" {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_or_expired_qr"})
		}

		user, err := re.App.FindRecordById("users", matchedUserID)
		if err != nil {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_or_expired_qr"})
		}
		if user.TokenKey() != matchedTokenKey {
			return re.JSON(http.StatusUnauthorized, map[string]any{"error": "invalid_or_expired_qr"})
		}

		freshToken, err := user.NewAuthToken()
		if err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "token_issue_failed"})
		}

		writeAuditLog(re.App, "qr.redeem", user.Email(), user.Id, "redeemed QR login session")

		return re.JSON(http.StatusOK, map[string]any{
			"ok":     true,
			"token":  freshToken,
			"record": user,
		})
	})
}
