package itest

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var (
	buildOnce sync.Once
	buildBin  string
	buildErr  error
	userSeq   atomic.Int64
	nodeSeq   atomic.Int64
)

func ensureBinary(t *testing.T) string {
	t.Helper()
	buildOnce.Do(func() {
		serverDir, err := filepath.Abs("..")
		if err != nil {
			buildErr = err
			return
		}
		binDir := filepath.Join(serverDir, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			buildErr = err
			return
		}
		buildBin = filepath.Join(binDir, "pocketbase")
		cmd := exec.Command("go", "build", "-o", buildBin, ".")
		cmd.Dir = serverDir
		out, err := cmd.CombinedOutput()
		if err != nil {
			buildErr = fmt.Errorf("go build pocketbase failed: %w\n%s", err, string(out))
			return
		}
	})
	if buildErr != nil {
		t.Fatalf("%v", buildErr)
	}
	return buildBin
}

// Client is a minimal HTTP client for testing PocketBase endpoints.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

func newClient(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(baseURL, "/"),
		token:   token,
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) Do(method, path string, body any) (int, map[string]any) {
	return c.DoWithHeaders(method, path, body, nil)
}

func (c *Client) DoWithHeaders(method, path string, body any, headers map[string]string) (int, map[string]any) {
	var bodyReader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, map[string]any{"_error": err.Error()}
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.baseURL+path, bodyReader)
	if err != nil {
		return 0, map[string]any{"_error": err.Error()}
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", c.token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, map[string]any{"_error": err.Error()}
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(resp.Body)
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out
}

// smtpSink is an embedded local SMTP server that captures emails (e.g. OTP codes).
type smtpSink struct {
	ln     net.Listener
	port   int
	mu     sync.Mutex
	emails []string
	closed chan struct{}
}

func startSMTPSink(t *testing.T) *smtpSink {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("start smtp sink: %v", err)
	}
	s := &smtpSink{
		ln:     ln,
		port:   ln.Addr().(*net.TCPAddr).Port,
		closed: make(chan struct{}),
	}
	go s.serve()
	return s
}

func (s *smtpSink) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			select {
			case <-s.closed:
				return
			default:
				return
			}
		}
		go s.handleConn(conn)
	}
}

func (s *smtpSink) handleConn(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	rw := bufio.NewReadWriter(bufio.NewReader(conn), bufio.NewWriter(conn))
	writeLine := func(line string) {
		_, _ = rw.WriteString(line + "\r\n")
		_ = rw.Flush()
	}

	writeLine("220 localhost ESMTP")
	for {
		line, err := rw.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.TrimSpace(line)
		upper := strings.ToUpper(cmd)
		switch {
		case strings.HasPrefix(upper, "EHLO"):
			writeLine("250-localhost")
			writeLine("250 AUTH PLAIN LOGIN")
		case strings.HasPrefix(upper, "HELO"):
			writeLine("250 localhost")
		case strings.HasPrefix(upper, "AUTH"):
			writeLine("235 2.7.0 Authentication successful")
		case strings.HasPrefix(upper, "MAIL FROM"):
			writeLine("250 OK")
		case strings.HasPrefix(upper, "RCPT TO"):
			writeLine("250 OK")
		case upper == "DATA":
			writeLine("354 End data with <CR><LF>.<CR><LF>")
			var msg strings.Builder
			for {
				dataLine, err := rw.ReadString('\n')
				if err != nil {
					return
				}
				if strings.TrimRight(dataLine, "\r\n") == "." {
					break
				}
				msg.WriteString(dataLine)
			}
			s.mu.Lock()
			s.emails = append(s.emails, msg.String())
			s.mu.Unlock()
			writeLine("250 OK")
		case upper == "RSET" || upper == "NOOP":
			writeLine("250 OK")
		case upper == "QUIT":
			writeLine("221 Bye")
			return
		default:
			writeLine("250 OK")
		}
	}
}

func (s *smtpSink) Count() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.emails)
}

func (s *smtpSink) WaitForEmail(t *testing.T, prevCount int, timeout time.Duration) string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		if len(s.emails) > prevCount {
			msg := s.emails[len(s.emails)-1]
			s.mu.Unlock()
			return msg
		}
		s.mu.Unlock()
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for email on local SMTP sink")
	return ""
}

func (s *smtpSink) Close() {
	select {
	case <-s.closed:
	default:
		close(s.closed)
		_ = s.ln.Close()
	}
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// Hub wraps a running PocketBase instance for integration tests.
type Hub struct {
	URL   string
	Super *Client
	Anon  *Client
	SMTP  *smtpSink

	cmd  *exec.Cmd
	logs *syncBuffer
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("find free port: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func startHub(t *testing.T) *Hub {
	t.Helper()
	return startHubWithEnv(t, nil)
}

func startHubWithEnv(t *testing.T, extraEnv map[string]string) *Hub {
	t.Helper()
	return startHubAt(t, t.TempDir(), filepath.Join("..", "pb_migrations"), filepath.Join("..", "pb_hooks"), extraEnv)
}

// startHubAt runs a hub on existing data, with the given migrations and hooks (upgrade tests).
func startHubAt(t *testing.T, dataDir, migrationsDir, hooksDir string, extraEnv map[string]string) *Hub {
	t.Helper()

	bin := ensureBinary(t)
	serverDir, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs server dir: %v", err)
	}
	if migrationsDir, err = filepath.Abs(migrationsDir); err != nil {
		t.Fatalf("abs migrations dir: %v", err)
	}
	if hooksDir, err = filepath.Abs(hooksDir); err != nil {
		t.Fatalf("abs hooks dir: %v", err)
	}
	publicDir := filepath.Join(serverDir, "pb_public")

	smtp := startSMTPSink(t)
	port := freePort(t)
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	baseURL := "http://" + addr

	env := os.Environ()
	envMap := map[string]string{
		"SMTP_HOST": "127.0.0.1",
		"SMTP_PORT": fmt.Sprintf("%d", smtp.port),
		"SMTP_USER": "test",
		"SMTP_PASS": "test",
		"SMTP_FROM": "hub@example.com",
		"APP_URL":   baseURL,
	}
	for k, v := range extraEnv {
		envMap[k] = v
	}
	for k, v := range envMap {
		if v == "" {
			continue
		}
		env = append(env, fmt.Sprintf("%s=%s", k, v))
	}

	const superEmail = "super@example.com"
	const superPass = "superpass1234"

	upsert := exec.Command(bin,
		"superuser", "upsert", superEmail, superPass,
		"--dir", dataDir,
		"--migrationsDir", migrationsDir,
		"--hooksDir", hooksDir,
	)
	upsert.Env = env
	if out, err := upsert.CombinedOutput(); err != nil {
		smtp.Close()
		t.Fatalf("superuser upsert failed: %v\n%s", err, string(out))
	}

	logs := &syncBuffer{}
	cmd := exec.Command(bin,
		"serve",
		"--http", addr,
		"--dir", dataDir,
		"--migrationsDir", migrationsDir,
		"--hooksDir", hooksDir,
		"--hooksWatch=false",
		"--publicDir", publicDir,
	)
	cmd.Env = env
	cmd.Stdout = logs
	cmd.Stderr = logs

	if err := cmd.Start(); err != nil {
		smtp.Close()
		t.Fatalf("start pocketbase: %v", err)
	}

	hub := &Hub{
		URL:  baseURL,
		Anon: newClient(baseURL, ""),
		SMTP: smtp,
		cmd:  cmd,
		logs: logs,
	}
	t.Cleanup(hub.Close)

	// Wait for /api/health
	deadline := time.Now().Add(10 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		status, _ := hub.Anon.Do(http.MethodGet, "/api/health", nil)
		if status == http.StatusOK {
			ready = true
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !ready {
		t.Fatalf("pocketbase did not become healthy at %s\nlogs:\n%s", baseURL, logs.String())
	}

	// Authenticate superuser
	status, body := hub.Anon.Do(http.MethodPost, "/api/collections/_superusers/auth-with-password", map[string]any{
		"identity": superEmail,
		"password": superPass,
	})
	if status != http.StatusOK {
		t.Fatalf("superuser auth failed: status=%d body=%v\nlogs:\n%s", status, body, logs.String())
	}
	token, _ := body["token"].(string)
	if token == "" {
		t.Fatalf("superuser auth returned empty token: %v", body)
	}
	hub.Super = newClient(baseURL, token)

	return hub
}

func (h *Hub) Logs() string {
	if h.logs == nil {
		return ""
	}
	return h.logs.String()
}

func (h *Hub) Close() {
	if h.cmd != nil && h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
		_, _ = h.cmd.Process.Wait()
		h.cmd = nil
	}
	if h.SMTP != nil {
		h.SMTP.Close()
		h.SMTP = nil
	}
}

var otpCodeRe = regexp.MustCompile(`\b(\d{6,8})\b`)

// NewUser creates an owner user via superuser and authenticates (satisfying MFA via local SMTP OTP if enabled).
func (h *Hub) NewUser(t *testing.T) *Client {
	t.Helper()
	seq := userSeq.Add(1)
	email := fmt.Sprintf("owner-%d@example.com", seq)
	password := "OwnerPass123456!"

	status, body := h.Super.Do(http.MethodPost, "/api/collections/users/records", map[string]any{
		"email":           email,
		"password":        password,
		"passwordConfirm": password,
		"name":            fmt.Sprintf("Owner %d", seq),
		"verified":        true,
	})
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create user failed: status=%d body=%v", status, body)
	}

	status, body = h.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-password", map[string]any{
		"identity": email,
		"password": password,
	})
	if status == http.StatusOK {
		token, _ := body["token"].(string)
		if token == "" {
			t.Fatalf("user auth returned empty token: %v", body)
		}
		return newClient(h.URL, token)
	}

	// Handle MFA challenge (401 with mfaId)
	mfaID, _ := body["mfaId"].(string)
	if status != http.StatusUnauthorized || mfaID == "" {
		t.Fatalf("user auth-with-password failed: status=%d body=%v", status, body)
	}

	prevEmails := h.SMTP.Count()
	otpStatus, otpBody := h.Anon.Do(http.MethodPost, "/api/collections/users/request-otp", map[string]any{
		"email": email,
	})
	if otpStatus != http.StatusOK {
		t.Fatalf("request-otp failed: status=%d body=%v", otpStatus, otpBody)
	}
	otpID, _ := otpBody["otpId"].(string)
	if otpID == "" {
		t.Fatalf("request-otp returned empty otpId: %v", otpBody)
	}

	msg := h.SMTP.WaitForEmail(t, prevEmails, 5*time.Second)
	matches := otpCodeRe.FindStringSubmatch(msg)
	if len(matches) < 2 {
		t.Fatalf("could not extract OTP code from email:\n%s", msg)
	}
	otpCode := matches[1]

	finalStatus, finalBody := h.Anon.Do(http.MethodPost, "/api/collections/users/auth-with-otp", map[string]any{
		"otpId":    otpID,
		"password": otpCode,
		"mfaId":    mfaID,
	})
	if finalStatus != http.StatusOK {
		t.Fatalf("auth-with-otp failed: status=%d body=%v", finalStatus, finalBody)
	}
	token, _ := finalBody["token"].(string)
	if token == "" {
		t.Fatalf("auth-with-otp returned empty token: %v", finalBody)
	}
	return newClient(h.URL, token)
}

// NewNode creates an enrolled node in the given workspace via superuser and authenticates as that node.
func (h *Hub) NewNode(t *testing.T, workspaceID string) (*Client, string) {
	t.Helper()
	seq := nodeSeq.Add(1)
	email := fmt.Sprintf("node-%d@example.com", seq)
	password := "NodeSecretPass1234567890!"

	status, body := h.Super.Do(http.MethodPost, "/api/collections/nodes/records", map[string]any{
		"email":           email,
		"password":        password,
		"passwordConfirm": password,
		"machine":         fmt.Sprintf("demo-host-%d", seq),
		"harness":         "claude-code",
		"workspace":       workspaceID,
		"revoked":         false,
		"verified":        true,
	})
	if status != http.StatusOK && status != http.StatusCreated {
		t.Fatalf("create node failed: status=%d body=%v", status, body)
	}
	nodeID, _ := body["id"].(string)
	if nodeID == "" {
		t.Fatalf("create node returned empty id: %v", body)
	}

	authStatus, authBody := h.Anon.Do(http.MethodPost, "/api/collections/nodes/auth-with-password", map[string]any{
		"identity": email,
		"password": password,
	})
	if authStatus != http.StatusOK {
		t.Fatalf("node auth failed: status=%d body=%v", authStatus, authBody)
	}
	token, _ := authBody["token"].(string)
	if token == "" {
		t.Fatalf("node auth returned empty token: %v", authBody)
	}
	return newClient(h.URL, token), nodeID
}
