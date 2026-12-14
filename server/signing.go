package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"ganigeorgiev.com/pocketbase/dbx"
	"ganigeorgiev.com/pocketbase/pocketbase/core"
)

func computeSigningKeyID(rawPub []byte) string {
	sum := sha256.Sum256(rawPub)
	return strings.ToUpper(hex.EncodeToString(sum[:8]))
}

func decodeEd25519PublicKey(b64url string) ([]byte, error) {
	cleaned := strings.TrimSpace(b64url)
	raw, err := base64.RawURLEncoding.DecodeString(cleaned)
	if err != nil {
		return nil, err
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, http.ErrContentLength
	}
	return raw, nil
}

func resolveNodeTokenForSigning(re *core.RequestEvent) (*core.Record, bool) {
	rawTok := strings.TrimSpace(re.Request.Header.Get("X-Cote-Node-Token"))
	if rawTok == "" {
		authHeader := strings.TrimSpace(re.Request.Header.Get("Authorization"))
		if strings.HasPrefix(strings.ToLower(authHeader), "bearer ") {
			cand := strings.TrimSpace(authHeader[7:])
			if strings.HasPrefix(cand, "cote_nt_") {
				rawTok = cand
			}
		}
	}
	if !strings.HasPrefix(rawTok, "cote_nt_") {
		return nil, false
	}
	hash := sha256HexStr(rawTok)
	matches, err := re.App.FindRecordsByFilter("nodes", "api_token_hash = {:h}", "", 1, 0, dbx.Params{"h": hash})
	if err != nil || len(matches) == 0 {
		return nil, false
	}
	if matches[0].GetBool("revoked") {
		return nil, false
	}
	return matches[0], true
}

func registerSigningRoutes(e *core.ServeEvent) {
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

	// GET /api/cote/signing-key (owner OR active non-revoked node; encrypted_backup is owner-only)
	e.Router.GET("/api/cote/signing-key", func(re *core.RequestEvent) error {
		re.Response.Header().Set("Cache-Control", "no-store")

		isOwner := false
		if re.Auth != nil {
			col := re.Auth.Collection().Name
			if col == "users" {
				isOwner = true
			} else if col == "nodes" {
				if re.Auth.GetBool("revoked") {
					return re.JSON(http.StatusUnauthorized, map[string]any{"error": "node_revoked"})
				}
			} else {
				return re.JSON(http.StatusForbidden, map[string]any{"error": "forbidden"})
			}
		} else {
			if _, ok := resolveNodeTokenForSigning(re); !ok {
				return re.JSON(http.StatusUnauthorized, map[string]any{"error": "authentication_required"})
			}
		}

		var recs []*core.Record
		var err error
		if isOwner {
			recs, err = re.App.FindRecordsByFilter("signing_keys", "user = {:uid}", "", 1, 0, dbx.Params{"uid": re.Auth.Id})
		} else {
			recs, err = re.App.FindRecordsByFilter("signing_keys", "id != ''", "-rotated_at", 1, 0)
		}
		if err != nil || len(recs) == 0 {
			return re.JSON(http.StatusOK, map[string]any{
				"enabled": false,
			})
		}

		rec := recs[0]
		resp := map[string]any{
			"enabled":    true,
			"key_id":     rec.GetString("key_id"),
			"public_key": rec.GetString("public_key"),
			"rotated_at": rec.GetString("rotated_at"),
		}
		if isOwner {
			backup := rec.GetString("encrypted_backup")
			resp["has_backup"] = backup != ""
			resp["encrypted_backup"] = backup
		}
		return re.JSON(http.StatusOK, resp)
	})

	// POST /api/cote/account/signing-key (owner-only)
	e.Router.POST("/api/cote/account/signing-key", func(re *core.RequestEvent) error {
		user, err := requireOwner(re)
		if err != nil {
			return nil
		}
		re.Response.Header().Set("Cache-Control", "no-store")

		var body struct {
			PublicKey       string `json:"public_key"`
			EncryptedBackup string `json:"encrypted_backup"`
		}
		if err := re.BindBody(&body); err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_json"})
		}

		pubB64 := strings.TrimSpace(body.PublicKey)
		rawPub, err := decodeEd25519PublicKey(pubB64)
		if err != nil {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_public_key"})
		}

		backup := strings.TrimSpace(body.EncryptedBackup)
		if len(backup) > 4096 {
			return re.JSON(http.StatusBadRequest, map[string]any{"error": "encrypted_backup_too_large"})
		}
		if backup != "" {
			var parsed map[string]any
			if err := json.Unmarshal([]byte(backup), &parsed); err != nil {
				return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_encrypted_backup"})
			}
			v, _ := parsed["v"].(float64)
			if int(v) != 1 {
				return re.JSON(http.StatusBadRequest, map[string]any{"error": "invalid_encrypted_backup"})
			}
		}

		keyID := computeSigningKeyID(rawPub)
		nowISO := time.Now().UTC().Format(time.RFC3339)
		isRotate := false

		if err := re.App.RunInTransaction(func(txApp core.App) error {
			recs, err := txApp.FindRecordsByFilter("signing_keys", "user = {:uid}", "", 1, 0, dbx.Params{"uid": user.Id})
			if err != nil {
				return err
			}
			var rec *core.Record
			if len(recs) > 0 {
				rec = recs[0]
				isRotate = true
			} else {
				col, err := txApp.FindCollectionByNameOrId("signing_keys")
				if err != nil {
					return err
				}
				rec = core.NewRecord(col)
				rec.Set("user", user.Id)
			}
			rec.Set("public_key", pubB64)
			rec.Set("key_id", keyID)
			rec.Set("encrypted_backup", backup)
			rec.Set("rotated_at", nowISO)
			return txApp.Save(rec)
		}); err != nil {
			return re.JSON(http.StatusInternalServerError, map[string]any{"error": "signing_key_save_failed"})
		}

		action := "signing_key.set"
		if isRotate {
			action = "signing_key.rotate"
		}
		writeAuditLog(re.App, action, user.Email(), keyID, "has_backup="+boolStr(backup != ""))

		return re.JSON(http.StatusOK, map[string]any{
			"ok":         true,
			"enabled":    true,
			"key_id":     keyID,
			"public_key": pubB64,
			"has_backup": backup != "",
			"rotated_at": nowISO,
		})
	})

	// POST /api/cote/account/signing-key/disable (owner-only, password-confirmed)
	e.Router.POST("/api/cote/account/signing-key/disable", func(re *core.RequestEvent) error {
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

		var oldKeyID string
		recs, err := re.App.FindRecordsByFilter("signing_keys", "user = {:uid}", "", 1, 0, dbx.Params{"uid": user.Id})
		if err == nil && len(recs) > 0 {
			oldKeyID = recs[0].GetString("key_id")
			if err := re.App.Delete(recs[0]); err != nil {
				return re.JSON(http.StatusInternalServerError, map[string]any{"error": "signing_key_delete_failed"})
			}
		}
		writeAuditLog(re.App, "signing_key.disable", user.Email(), oldKeyID, "control signing disabled")

		return re.JSON(http.StatusOK, map[string]any{
			"ok":      true,
			"enabled": false,
		})
	})
}

func boolStr(v bool) string {
	if v {
		return "true"
	}
	return "false"
}
