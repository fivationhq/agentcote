package itest

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strings"
	"testing"
	"time"
)

func consoleChallenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestConsoleLogin(t *testing.T) {
	hub := startHubWithEnv(t, map[string]string{"COTE_CONSOLE_LOGIN_TTL_SEC": "2"})
	owner := hub.NewUser(t)
	ws := mustCreate(t, hub.Super, "workspaces", map[string]any{"name": "Acme", "status_interval_min": 30})
	node, _ := hub.NewNode(t, ws)
	const verifier = "demo-verifier-0123456789-0123456789-abcdefg"

	approve := func() string {
		t.Helper()
		st, body := owner.Do(http.MethodPost, "/api/cote/auth/console/approve", map[string]any{"challenge": consoleChallenge(verifier)})
		code, _ := body["code"].(string)
		if st != http.StatusOK || len(code) != 43 {
			t.Fatalf("approve: %d %v", st, body)
		}
		return code
	}
	redeem := func(code, v string) (int, map[string]any) {
		return hub.Anon.Do(http.MethodPost, "/api/cote/auth/console/redeem", map[string]any{"code": code, "verifier": v})
	}
	refused := func(name, code, v string) {
		t.Helper()
		if st, body := redeem(code, v); st != http.StatusUnauthorized || body["error"] != "invalid_or_expired_code" {
			t.Errorf("%s: want 401 invalid_or_expired_code, got %d %v", name, st, body)
		}
	}

	body := map[string]any{"challenge": consoleChallenge(verifier)}
	if st, _ := hub.Anon.Do(http.MethodPost, "/api/cote/auth/console/approve", body); st != http.StatusUnauthorized {
		t.Errorf("anonymous approve: %d", st)
	}
	if st, _ := node.Do(http.MethodPost, "/api/cote/auth/console/approve", body); st != http.StatusForbidden {
		t.Errorf("machine approve: %d", st)
	}
	for _, bad := range []string{"", "short", consoleChallenge(verifier) + "A", "!" + consoleChallenge(verifier)[1:]} {
		if st, b := owner.Do(http.MethodPost, "/api/cote/auth/console/approve", map[string]any{"challenge": bad}); st != http.StatusBadRequest || b["error"] != "invalid_challenge" {
			t.Errorf("challenge %q: %d %v", bad, st, b)
		}
	}

	code := approve()
	st, res := redeem(code, verifier)
	token, _ := res["token"].(string)
	if st != http.StatusOK || token == "" || res["record"] == nil {
		t.Fatalf("redeem: %d %v", st, res)
	}
	if email, _ := res["record"].(map[string]any)["email"].(string); !strings.HasSuffix(email, "@example.com") {
		t.Errorf("the owner can't see who they signed in as: %v", res["record"])
	}
	if st, _ := newClient(hub.URL, token).Do(http.MethodGet, "/api/cote/sessions", nil); st != http.StatusOK {
		t.Errorf("the login doesn't work: %d", st)
	}
	refused("second use", code, verifier)
	refused("empty", "", "")

	code = approve()
	refused("wrong verifier", code, "another-verifier-0123456789-0123456789-abcd")
	refused("right verifier after a wrong one", code, verifier)

	code = approve()
	for i := 0; i < 5; i++ {
		approve()
	}
	refused("pushed out by five newer ones", code, verifier)

	code = approve()
	time.Sleep(2100 * time.Millisecond)
	refused("expired", code, verifier)

	code = approve()
	users := hub.Super
	_, list := users.Do(http.MethodGet, "/api/collections/users/records", nil)
	id := list["items"].([]any)[0].(map[string]any)["id"].(string)
	if st, b := users.Do(http.MethodPatch, "/api/collections/users/records/"+id, map[string]any{
		"password": "NewOwnerPass1234567890!", "passwordConfirm": "NewOwnerPass1234567890!",
	}); st != http.StatusOK {
		t.Fatalf("change password: %d %v", st, b)
	}
	refused("after a password change", code, verifier)
}
