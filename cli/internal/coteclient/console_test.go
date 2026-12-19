package coteclient

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"agentcote/cli/internal/signing"
)

func TestConsoleMatchCode(t *testing.T) {
	// The same example is in dashboard/consolelogin.test.js.
	if got := ConsoleMatchCode("E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM"); got != "0D2-99B" {
		t.Fatalf("got %s", got)
	}
}

func TestBrowserLogin(t *testing.T) {
	var verifier string
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Code, Verifier string }
		_ = json.NewDecoder(r.Body).Decode(&req)
		if r.URL.Path != "/api/cote/auth/console/redeem" || req.Code != "good-code" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		verifier = req.Verifier
		_, _ = w.Write([]byte(`{"ok":true,"token":"owner-jwt","record":{"email":"owner@example.com"}}`))
	}))
	defer hub.Close()

	var link, callback string
	get := func(u string) (int, string) {
		resp, err := http.Get(u)
		if err != nil {
			t.Errorf("get: %v", err)
			return 0, ""
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	open := func(u, match string) error {
		if len(match) != 7 {
			t.Errorf("matching code %q", match)
		}
		link = u
		_, frag, _ := strings.Cut(u, "#/console?")
		q, err := url.ParseQuery(frag)
		if err != nil {
			t.Fatal(err)
		}
		callback = "http://127.0.0.1:" + q.Get("port")
		go func() {
			if st, _ := get(callback + "/other"); st != http.StatusNotFound {
				t.Errorf("other path: %d", st)
			}
			if st, _ := get(callback + "/callback?code=good-code&state=wrong"); st != http.StatusBadRequest {
				t.Errorf("wrong state: %d", st)
			}
			if st, b := get(callback + "/callback?code=good-code&state=" + q.Get("state")); st != http.StatusOK || !strings.Contains(b, "return to the terminal") {
				t.Errorf("right state: %d %s", st, b)
			}
		}()
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	token, email, err := New(hub.URL, 2*time.Second).BrowserLogin(ctx, open)
	if err != nil || token != "owner-jwt" || email != "owner@example.com" {
		t.Fatalf("got %q %q %v", token, email, err)
	}
	if len(verifier) != 43 || strings.Contains(link, verifier) || strings.Contains(link, "good-code") {
		t.Errorf("verifier %q, link %s", verifier, link)
	}
	if !strings.HasPrefix(link, hub.URL+"/#/console?") {
		t.Errorf("link %s", link)
	}
	time.Sleep(100 * time.Millisecond)
	if resp, err := http.Get(callback + "/callback"); err == nil {
		resp.Body.Close()
		t.Error("the listener is still open")
	}
}

func TestBrowserLoginCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer hub.Close()
	_, _, err := New(hub.URL, time.Second).BrowserLogin(ctx, func(string, string) error { cancel(); return errors.New("no browser") })
	if !errors.Is(err, context.Canceled) || time.Since(start) > time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
}

func TestLoginNeedsHTTPS(t *testing.T) {
	for base, ok := range map[string]bool{
		"https://cote.example.com": true, "http://127.0.0.1:8090": true, "http://localhost:8090": true, "http://[::1]:8090": true,
		"http://cote.example.com": false, "http://localhost.example.com": false, "http://192.168.1.5:8090": false, "ftp://127.0.0.1": false,
	} {
		if err := New(base, time.Second).LoginAllowed(); (err == nil) != ok {
			t.Errorf("%s: %v", base, err)
		}
	}
	opened := false
	_, _, err := New("http://cote.example.com", time.Second).BrowserLogin(context.Background(), func(string, string) error { opened = true; return nil })
	if err == nil || opened {
		t.Errorf("plain http: err %v, opened %v", err, opened)
	}
}

func TestRedeemDoesNotFollowRedirects(t *testing.T) {
	leaked := false
	other := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { leaked = true }))
	defer other.Close()
	hub := httptest.NewServer(http.RedirectHandler(other.URL, http.StatusTemporaryRedirect))
	defer hub.Close()
	if _, _, err := New(hub.URL, time.Second).RedeemQRCode("ABCD-EFGH"); err == nil || leaked {
		t.Fatalf("err %v, code sent to the other host: %v", err, leaked)
	}
}

// A pairing code works over plain http as before: a hub inside a tailnet has no https.
func TestPairingOverPlainHTTP(t *testing.T) {
	c := New("http://cote.example.com", time.Second)
	c.httpClient.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"token":"t","record":{"email":"owner@example.com"}}`))}, nil
	})
	if token, _, err := c.RedeemQRCode("ABCD-EFGH"); err != nil || token != "t" {
		t.Fatalf("got %q %v", token, err)
	}
}

// The hub said 200 but the rest got lost: the message may well be queued.
func TestSendExpectedLostReply(t *testing.T) {
	hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "100")
		_, _ = w.Write([]byte(`{"mess`))
	}))
	defer hub.Close()
	if _, err := New(hub.URL, time.Second).SendExpected("t", signing.Envelope{SessionID: "s", Kind: "instruct", Body: "x"}, "p", ""); !errors.Is(err, ErrNoReply) {
		t.Fatalf("got %v", err)
	}
}

// Something between here and the hub may answer 200 without the hub having queued anything.
func TestSendExpectedNeedsAMessageID(t *testing.T) {
	for _, body := range []string{`{}`, `{"message_id":"m1`, ``} {
		hub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		_, err := New(hub.URL, time.Second).SendExpected("t", signing.Envelope{SessionID: "s", Kind: "instruct", Body: "x"}, "p", "")
		hub.Close()
		if !errors.Is(err, ErrNoReply) {
			t.Errorf("%q: got %v", body, err)
		}
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
