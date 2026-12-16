package coteclient

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"agentcote/cli/internal/config"
)

func makeTestJWT(exp time.Time) string {
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payloadBytes, _ := json.Marshal(map[string]any{"exp": exp.Unix(), "id": "node-1"})
	payload := base64.RawURLEncoding.EncodeToString(payloadBytes)
	return header + "." + payload + ".sig"
}

func TestTokenCachedAndRefreshed(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))

	var authCalls atomic.Int32
	var eventCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/collections/nodes/auth-with-password":
			n := authCalls.Add(1)
			tok := makeTestJWT(time.Now().Add(time.Hour))
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"token": tok,
				"record": map[string]any{
					"id": fmt.Sprintf("node-1"),
				},
				"call": n,
			})
		case "/api/cote/event":
			eventCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	client := New(srv.URL, 2*time.Second)

	tok1, err := client.AuthNodeFor("node-1", "node-1@nodes.local", "pw-demo")
	if err != nil {
		t.Fatalf("first AuthNodeFor failed: %v", err)
	}
	if err := client.Event(tok1, Event{HarnessSessionID: "s1", ProjectKey: "github.com/acme/demo-api", Type: "session.start"}); err != nil {
		t.Fatalf("first Event failed: %v", err)
	}

	// Verify token cache file mode 0600.
	tokPath := filepath.Join(config.StateDir(), "token-node-1")
	info, err := os.Stat(tokPath)
	if err != nil {
		t.Fatalf("stat token cache: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected token file mode 0600, got %04o", perm)
	}

	// Second call on same client (memory cache) and on fresh client (disk cache) should not re-auth.
	tok2, err := client.AuthNodeFor("node-1", "node-1@nodes.local", "pw-demo")
	if err != nil {
		t.Fatalf("second AuthNodeFor failed: %v", err)
	}
	if tok2 != tok1 {
		t.Fatalf("expected cached token, got different token")
	}

	client2 := New(srv.URL, 2*time.Second)
	tok3, err := client2.AuthNodeFor("node-1", "node-1@nodes.local", "pw-demo")
	if err != nil {
		t.Fatalf("disk-cached AuthNodeFor failed: %v", err)
	}
	if tok3 != tok1 {
		t.Fatalf("expected disk-cached token, got different token")
	}
	if err := client2.Event(tok3, Event{HarnessSessionID: "s1", ProjectKey: "github.com/acme/demo-api", Type: "turn.end"}); err != nil {
		t.Fatalf("second Event failed: %v", err)
	}
	if got := authCalls.Load(); got != 1 {
		t.Fatalf("expected 1 auth call for two emits, got %d", got)
	}

	// Overwrite disk cache with a token expiring in 2 minutes (within 5-min refresh window).
	soonExpired := makeTestJWT(time.Now().Add(2 * time.Minute))
	if err := os.WriteFile(tokPath, []byte(soonExpired), 0600); err != nil {
		t.Fatalf("write expiring token: %v", err)
	}

	client3 := New(srv.URL, 2*time.Second)
	tok4, err := client3.AuthNodeFor("node-1", "node-1@nodes.local", "pw-demo")
	if err != nil {
		t.Fatalf("refresh AuthNodeFor failed: %v", err)
	}
	if tok4 == soonExpired {
		t.Fatal("expected refreshed token, got soon-expired token")
	}
	if got := authCalls.Load(); got != 2 {
		t.Fatalf("expected 2 auth calls after expiry refresh, got %d", got)
	}
}

func TestOnlyCoteclientImportsNetHTTP(t *testing.T) {
	cliRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatalf("abs cli root: %v", err)
	}

	fset := token.NewFileSet()
	err = filepath.WalkDir(cliRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(cliRoot, path)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if strings.HasPrefix(relSlash, "internal/coteclient/") {
			return nil
		}

		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Errorf("parse %s: %v", relSlash, err)
			return nil
		}
		for _, imp := range f.Imports {
			unq, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if unq == "net/http" || strings.HasPrefix(unq, "net/http/") {
				t.Errorf("non-coteclient file %s imports %q", relSlash, unq)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk cli root: %v", err)
	}
}

func TestTelemetryHeadersAndGitHubTokenHostGuard(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("COTE_ANTIGRAVITY_HOOKS_FILE", filepath.Join(t.TempDir(), "hooks.json"))
	t.Setenv("GITHUB_TOKEN", "ghp_super_secret_should_not_leak")

	var gotMode, gotVer, gotAuthOnUpdate string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/cote/me":
			gotMode = r.Header.Get("X-Cote-Mode")
			gotVer = r.Header.Get("X-Cote-Version")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"node_id":"n1","workspace":"w1"}`))
		case "/latest.json":
			gotAuthOnUpdate = r.Header.Get("Authorization")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"tag_name":"v1.2.3"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := New(srv.URL, 2*time.Second).WithTelemetry("control", "v1.2.3")
	if _, _, err := c.Me("tok"); err != nil {
		t.Fatalf("Me failed: %v", err)
	}
	if gotMode != "control" || gotVer != "v1.2.3" {
		t.Fatalf("expected X-Cote-Mode=control and X-Cote-Version=v1.2.3, got mode=%q ver=%q", gotMode, gotVer)
	}

	// Non-GitHub host MUST NEVER receive GITHUB_TOKEN
	tag, err := LatestReleaseTag(srv.URL+"/latest.json", 2*time.Second)
	if err != nil || tag != "v1.2.3" {
		t.Fatalf("LatestReleaseTag failed: tag=%q err=%v", tag, err)
	}
	if gotAuthOnUpdate != "" {
		t.Fatalf("GITHUB_TOKEN leaked to non-GitHub host! Authorization=%q", gotAuthOnUpdate)
	}

	// Verify host guard helper directly
	if !isGitHubHost("api.github.com") || !isGitHubHost("github.com") {
		t.Fatalf("expected api.github.com and github.com to be allowed")
	}
	if isGitHubHost("evil.github.com.example.com") || isGitHubHost("127.0.0.1") {
		t.Fatalf("expected non-GitHub hosts to be rejected")
	}
}

func TestClientSendsInstallationHeader(t *testing.T) {
	var got string
	var present bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("X-Cote-Install")
		_, present = r.Header["X-Cote-Install"]
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"node_id":"n1","workspace":"w1"}`))
	}))
	defer srv.Close()

	if _, _, err := New(srv.URL, 2*time.Second).WithInstallation("abc123").Me("tok"); err != nil {
		t.Fatal(err)
	}
	if got != "abc123" {
		t.Fatalf("header = %q", got)
	}
	if _, _, err := New(srv.URL, 2*time.Second).WithInstallation("").Me("tok"); err != nil {
		t.Fatal(err)
	}
	if present {
		t.Fatalf("header should be absent when ID empty")
	}
}
