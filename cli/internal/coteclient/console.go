package coteclient

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ErrSessionChanged means the session moved on from what the sender was looking at. Nothing was queued.
var ErrSessionChanged = errors.New("the session has changed")

// ErrNoReply means the hub didn't answer, so it is unknown whether it acted.
var ErrNoReply = errors.New("no reply from the hub")

// LoginAllowed refuses a hub address over which a login would travel unprotected.
func (c *Client) LoginAllowed() error {
	u, err := url.Parse(c.baseURL)
	if err == nil && u.Scheme == "https" {
		return nil
	}
	if err == nil && u.Scheme == "http" {
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
			return nil
		}
	}
	return errors.New("Signing in needs https, because the login would travel unprotected.")
}

// redeemLogin exchanges a code for an owner login. It never follows a redirect:
// the code must reach this hub and no other.
func (c *Client) redeemLogin(path string, payload any) (int, []byte, error) {
	direct := &Client{baseURL: c.baseURL, mode: c.mode, cliVersion: c.cliVersion, memTokens: map[string]string{}}
	direct.httpClient = &http.Client{
		Timeout:       c.httpClient.Timeout,
		Transport:     c.httpClient.Transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return direct.postJSON(path, "", payload)
}

func parseLogin(status int, raw []byte) (token, email string, err error) {
	if status < 200 || status >= 300 {
		return "", "", fmt.Errorf("sign in: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Token  string `json:"token"`
		Record struct {
			Email string `json:"email"`
		} `json:"record"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", "", fmt.Errorf("sign in: %w", err)
	}
	if strings.TrimSpace(resp.Token) == "" {
		return "", "", errors.New("sign in: empty token in response")
	}
	return resp.Token, resp.Record.Email, nil
}

// ConsoleMatchCode is the short code the terminal and the approval page both
// show, so the owner can see that the page belongs to this terminal.
func ConsoleMatchCode(challenge string) string {
	sum := sha256.Sum256([]byte(challenge))
	s := strings.ToUpper(hex.EncodeToString(sum[:3]))
	return s[:3] + "-" + s[3:]
}

func randomURLToken(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// BrowserLogin signs the owner in through a browser that is already signed in
// to the hub. open gets the page address and the matching code; its error is
// ignored, because the owner can open the address by hand. Ends with ctx.
func (c *Client) BrowserLogin(ctx context.Context, open func(link, match string) error) (token, email string, err error) {
	if err := c.LoginAllowed(); err != nil {
		return "", "", err
	}
	verifier, err := randomURLToken(32)
	if err != nil {
		return "", "", err
	}
	state, err := randomURLToken(16)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	// An older hub has no approval page either, and the owner would wait for nothing.
	// A hub that has the route refuses an empty code.
	if _, _, err := c.redeemLogin("/api/cote/auth/console/redeem", map[string]string{}); err != nil {
		return "", "", err
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", err
	}
	codes := make(chan string, 1)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /callback", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		q := r.URL.Query()
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(state)) != 1 || q.Get("code") == "" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "This sign-in link is not valid. Start cote console again.\n")
			return
		}
		_, _ = io.WriteString(w, "Approved. You can close this tab and return to the terminal.\n")
		select {
		case codes <- q.Get("code"):
		default:
		}
	})
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = srv.Shutdown(stop) // lets the page above finish loading
		_ = srv.Close()
	}()

	query := url.Values{
		"port":      {strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)},
		"state":     {state},
		"challenge": {challenge},
	}
	_ = open(c.baseURL+"/#/console?"+query.Encode(), ConsoleMatchCode(challenge))

	select {
	case <-ctx.Done():
		return "", "", ctx.Err()
	case code := <-codes:
		status, raw, err := c.redeemLogin("/api/cote/auth/console/redeem", map[string]string{"code": code, "verifier": verifier})
		if err != nil {
			return "", "", err
		}
		if status == http.StatusUnauthorized {
			return "", "", fmt.Errorf("%w: the sign-in expired", ErrUnauthorized)
		}
		return parseLogin(status, raw)
	}
}
