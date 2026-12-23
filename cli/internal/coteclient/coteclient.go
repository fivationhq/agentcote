package coteclient

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"agentcote/cli/internal/config"
	"agentcote/cli/internal/signing"
)

const tokenRefreshSkew = 5 * time.Minute

var (
	// ErrUnauthorized is returned when the hub responds with HTTP 401.
	ErrUnauthorized = errors.New("hub unauthorized")
	// ErrRejected is returned when the hub will never accept this event.
	ErrRejected = errors.New("rejected by the hub")
	// ErrGone is returned when an enrollment has expired or was already collected.
	ErrGone = errors.New("enrollment expired or already collected")
)

// EnrollStart is the response from POST /api/hub/enroll/start.
type EnrollStart struct {
	EnrollID   string `json:"enroll_id"`
	Code       string `json:"code"`
	PollSecret string `json:"poll_secret"`
	Expires    string `json:"expires"`
}

// Cred is a single per-workspace node credential returned by EnrollPoll.
type Cred struct {
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
	NodeID        string `json:"node_id"`
	Identity      string `json:"identity"`
	Password      string `json:"password"`
}

// Event is the payload sent to POST /api/hub/event.
type Event struct {
	HarnessSessionID string         `json:"harness_session_id"`
	ProjectKey       string         `json:"project_key"`
	Type             string         `json:"type"`
	Payload          map[string]any `json:"payload,omitempty"`
	HeldMS           int64          `json:"held_ms,omitempty"` // how long it waited for the hub
	Waits            bool           `json:"waits,omitempty"`   // the hook will wait for the answer if a console is open
}

// Project is the payload sent to POST /api/hub/project.
type Project struct {
	Key    string `json:"key"`
	Title  string `json:"title,omitempty"`
	Goal   string `json:"goal,omitempty"`
	Status string `json:"status,omitempty"`
}

// ProjectRecord is a project record returned by PocketBase's projects collection.
type ProjectRecord struct {
	ID        string `json:"id"`
	Workspace string `json:"workspace"`
	Key       string `json:"key"`
	Title     string `json:"title"`
	Goal      string `json:"goal"`
	Status    string `json:"status"`
	Env       string `json:"env"`
	Archived  bool   `json:"archived"`
}

// EventRecord is an event record returned by PocketBase's events collection.
type EventRecord struct {
	ID        string         `json:"id"`
	Session   string         `json:"session"`
	Type      string         `json:"type"`
	At        string         `json:"at"`
	Payload   map[string]any `json:"payload"`
	Truncated bool           `json:"truncated"`
}

// SigningKeyInfo describes the owner's Ed25519 control signing key returned by GET /api/cote/signing-key.
type SigningKeyInfo struct {
	Enabled         bool   `json:"enabled"`
	KeyID           string `json:"key_id,omitempty"`
	PublicKey       string `json:"public_key,omitempty"`
	RotatedAt       string `json:"rotated_at,omitempty"`
	HasBackup       bool   `json:"has_backup,omitempty"`
	EncryptedBackup string `json:"encrypted_backup,omitempty"`
}

// LeasedMessage is a control message returned by POST /api/cote/lease.
type LeasedMessage struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	Body   string `json:"body"`
	Choice string `json:"choice"`
	// Question is the start of the question an answer belongs to. The signature
	// doesn't cover it: it is context from the hub, not the owner's words.
	Question   string `json:"question,omitempty"`
	Seq        int    `json:"seq"`
	Created    string `json:"created"`
	SigVersion string `json:"sig_version,omitempty"`
	SigKeyID   string `json:"sig_key_id,omitempty"`
	SigNonce   string `json:"sig_nonce,omitempty"`
	SigAt      int64  `json:"sig_at,omitempty"`
	SigExpires int64  `json:"sig_expires,omitempty"`
	Signature  string `json:"signature,omitempty"`
}

// LeaseResult is the response from POST /api/cote/lease.
type LeaseResult struct {
	SessionID string          `json:"session_id"`
	LeaseGen  string          `json:"lease_gen"`
	Messages  []LeasedMessage `json:"messages"`

	// Set by LeaseAnswer only.
	RequestOpen bool `json:"request_open"`
	ConsoleOpen bool `json:"console_open"`
}

// SessionSummary describes an active session returned by GET /api/cote/sessions.
type SessionSummary struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	ProjectKey    string `json:"project_key"`
	ProjectTitle  string `json:"project_title"`
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
	NodeID        string `json:"node_id"`
	Machine       string `json:"machine"`
	NodeLabel     string `json:"node_label"`
	Harness       string `json:"harness"`
	ModeCap       string `json:"mode_cap"`
	State         string `json:"state"`
	LastEventAt   string `json:"last_event_at"`
	LastStatus    string `json:"last_status,omitempty"`
	OpenRequest   any    `json:"open_request,omitempty"`
}

// Client is the sole HTTP client for the CLI.
type Client struct {
	baseURL       string
	httpClient    *http.Client
	mode          string
	cliVersion    string
	signingPolicy string
	installID     string

	mu        sync.Mutex
	memTokens map[string]string
}

// New constructs a Client whose every HTTP call enforces timeout.
func New(baseURL string, timeout time.Duration) *Client {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &Client{
		baseURL:    strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		httpClient: &http.Client{Timeout: timeout},
		memTokens:  map[string]string{},
	}
}

// SetTimeout changes the time limit of the following requests.
func (c *Client) SetTimeout(d time.Duration) { c.httpClient.Timeout = d }

// SetTelemetry configures X-Cote-Mode and X-Cote-Version headers sent on hub requests.
func (c *Client) SetTelemetry(mode, cliVersion string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == config.ModeMonitor || m == config.ModeControl {
		c.mode = m
	} else if m == "" {
		c.mode = ""
	}
	v := strings.TrimSpace(cliVersion)
	if len(v) > 40 {
		v = v[:40]
	}
	c.cliVersion = v
}

// WithTelemetry sets telemetry headers and returns c for chaining.
func (c *Client) WithTelemetry(mode, cliVersion string) *Client {
	c.SetTelemetry(mode, cliVersion)
	return c
}

// WithSigningPolicy configures the X-Cote-Signed telemetry header ("required", "pinned", or "off").
func (c *Client) WithSigningPolicy(policy string) *Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	p := strings.ToLower(strings.TrimSpace(policy))
	if p == "required" || p == "pinned" || p == "off" {
		c.signingPolicy = p
	}
	return c
}

// WithInstallation sets the X-Cote-Install header value (omitted when empty).
func (c *Client) WithInstallation(id string) *Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.installID = strings.TrimSpace(id)
	return c
}

// GetSigningKey fetches the hub's active owner Ed25519 signing key info via GET /api/cote/signing-key.
func (c *Client) GetSigningKey(token string) (SigningKeyInfo, error) {
	var out SigningKeyInfo
	status, raw, err := c.getJSON("/api/cote/signing-key", token)
	if err != nil {
		return out, err
	}
	if status == http.StatusUnauthorized {
		return out, ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return out, fmt.Errorf("get signing key: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("get signing key decode: %w", err)
	}
	return out, nil
}

// EnrollStart initiates node enrollment for (machine, harness).
func (c *Client) EnrollStart(machine, harness string) (EnrollStart, error) {
	var out EnrollStart
	body := map[string]string{
		"machine": machine,
		"harness": harness,
	}
	status, raw, err := c.postJSON("/api/cote/enroll/start", "", body)
	if err != nil {
		return out, err
	}
	if status < 200 || status >= 300 {
		return out, fmt.Errorf("enroll start: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("enroll start decode: %w", err)
	}
	return out, nil
}

// EnrollPoll polls for enrollment approval and credentials.
func (c *Client) EnrollPoll(id, pollSecret string) (string, []Cred, error) {
	body := map[string]string{
		"enroll_id":   id,
		"poll_secret": pollSecret,
	}
	status, raw, err := c.postJSON("/api/cote/enroll/poll", "", body)
	if err != nil {
		return "", nil, err
	}
	if status == http.StatusGone {
		return "", nil, ErrGone
	}
	if status < 200 || status >= 300 {
		return "", nil, fmt.Errorf("enroll poll: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Status      string `json:"status"`
		Credentials []Cred `json:"credentials"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", nil, fmt.Errorf("enroll poll decode: %w", err)
	}
	return resp.Status, resp.Credentials, nil
}

// AuthNode authenticates a node with identity and password, using memory and
// disk token caching when available.
func (c *Client) AuthNode(identity, password string) (string, error) {
	return c.AuthNodeFor("", identity, password)
}

// AuthNodeFor authenticates a node, checking memory and <StateDir>/token-<nodeID>
// before calling /api/collections/nodes/auth-with-password.
func (c *Client) AuthNodeFor(nodeID, identity, password string) (string, error) {
	cacheKey := nodeID
	if cacheKey == "" {
		cacheKey = identity
	}

	c.mu.Lock()
	if tok, ok := c.memTokens[cacheKey]; ok && jwtValidFor(tok, tokenRefreshSkew) {
		c.mu.Unlock()
		return tok, nil
	}
	c.mu.Unlock()

	if nodeID != "" {
		if tok, ok := readCachedToken(nodeID); ok && jwtValidFor(tok, tokenRefreshSkew) {
			c.mu.Lock()
			c.memTokens[cacheKey] = tok
			c.mu.Unlock()
			return tok, nil
		}
	}

	body := map[string]string{
		"identity": identity,
		"password": password,
	}
	status, raw, err := c.postJSON("/api/collections/nodes/auth-with-password", "", body)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized || status == http.StatusBadRequest {
		return "", fmt.Errorf("%w: status %d", ErrUnauthorized, status)
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("auth node: status %d: %s", status, strings.TrimSpace(string(raw)))
	}

	var resp struct {
		Token  string `json:"token"`
		Record struct {
			ID string `json:"id"`
		} `json:"record"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("auth node decode: %w", err)
	}
	if resp.Token == "" {
		return "", errors.New("auth node: empty token in response")
	}

	diskID := nodeID
	if diskID == "" {
		diskID = resp.Record.ID
	}

	c.mu.Lock()
	c.memTokens[cacheKey] = resp.Token
	if diskID != "" {
		c.memTokens[diskID] = resp.Token
	}
	c.mu.Unlock()

	if diskID != "" {
		_ = writeCachedToken(diskID, resp.Token)
	}
	return resp.Token, nil
}

// InvalidateToken clears both the in-memory and on-disk cached token for nodeID.
func (c *Client) InvalidateToken(nodeID string) {
	if nodeID == "" {
		return
	}
	c.mu.Lock()
	delete(c.memTokens, nodeID)
	c.mu.Unlock()
	_ = os.Remove(tokenFilePath(nodeID))
}

// Event sends a session event to POST /api/hub/event.
func (c *Client) Event(token string, ev Event) error {
	_, err := c.EventFull(token, ev)
	return err
}

// EventResult is what the hub says about a question that was just raised.
// An older hub leaves both empty.
type EventResult struct {
	RequestID   string `json:"request_id"`
	ConsoleOpen bool   `json:"console_open"`
}

// EventFull posts an event and returns the hub's answer.
func (c *Client) EventFull(token string, ev Event) (EventResult, error) {
	var resp struct {
		EventResult
		StatusIntervalMin int `json:"status_interval_min"`
	}
	status, raw, err := c.postJSON("/api/cote/event", token, ev)
	if err != nil {
		return resp.EventResult, err
	}
	if status == http.StatusUnauthorized {
		return resp.EventResult, ErrUnauthorized
	}
	if status == http.StatusBadRequest || status == http.StatusForbidden {
		return resp.EventResult, fmt.Errorf("event: status %d: %s: %w", status, strings.TrimSpace(string(raw)), ErrRejected)
	}
	if status < 200 || status >= 300 {
		return resp.EventResult, fmt.Errorf("event: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	if json.Unmarshal(raw, &resp) == nil && resp.StatusIntervalMin >= 5 && resp.StatusIntervalMin <= 60 {
		_ = CacheServerIntervalMin(resp.StatusIntervalMin)
	}
	return resp.EventResult, nil
}

// UpsertProject creates or updates a project via POST /api/hub/project.
func (c *Client) UpsertProject(token string, p Project) (string, error) {
	status, raw, err := c.postJSON("/api/cote/project", token, p)
	if err != nil {
		return "", err
	}
	if status == http.StatusUnauthorized {
		return "", ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("upsert project: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		ProjectID string `json:"project_id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", fmt.Errorf("upsert project decode: %w", err)
	}
	return resp.ProjectID, nil
}

// ArchiveProjectResult describes the server response from POST /api/cote/project/archive.
type ArchiveProjectResult struct {
	Found         bool   `json:"found"`
	ProjectID     string `json:"project_id"`
	Archived      bool   `json:"archived"`
	SessionsEnded int    `json:"sessions_ended"`
}

// ArchiveProject archives a project (and ends its active sessions) via POST /api/cote/project/archive.
func (c *Client) ArchiveProject(token, key string) (ArchiveProjectResult, error) {
	status, raw, err := c.postJSON("/api/cote/project/archive", token, map[string]string{"key": key})
	if err != nil {
		return ArchiveProjectResult{}, err
	}
	if status == http.StatusUnauthorized {
		return ArchiveProjectResult{}, ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return ArchiveProjectResult{}, fmt.Errorf("archive project: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp ArchiveProjectResult
	if err := json.Unmarshal(raw, &resp); err != nil {
		return ArchiveProjectResult{}, fmt.Errorf("archive project decode: %w", err)
	}
	return resp, nil
}

// Health checks GET /api/health on the hub.
func (c *Client) Health() error {
	status, raw, err := c.getJSON("/api/health", "")
	if err != nil {
		return err
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("health: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	return nil
}

// Me verifies a node token against GET /api/hub/me and returns its node_id and workspace.
func (c *Client) Me(token string) (nodeID, workspaceID string, err error) {
	status, raw, err := c.getJSON("/api/cote/me", token)
	if err != nil {
		return "", "", err
	}
	if status == http.StatusUnauthorized {
		return "", "", ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return "", "", fmt.Errorf("me: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		NodeID            string `json:"node_id"`
		Workspace         string `json:"workspace"`
		WorkspaceName     string `json:"workspace_name"`
		StatusIntervalMin int    `json:"status_interval_min"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return "", "", fmt.Errorf("me decode: %w", err)
	}
	if resp.StatusIntervalMin >= 5 && resp.StatusIntervalMin <= 60 {
		_ = CacheServerIntervalMin(resp.StatusIntervalMin)
	}
	return resp.NodeID, resp.Workspace, nil
}

// CacheServerIntervalMin writes the server-provided status_interval_min to
// <StateDir>/server-interval-min (mode 0600) for local hook reminders.
func CacheServerIntervalMin(mins int) error {
	if mins < 5 || mins > 60 {
		return nil
	}
	dir := config.StateDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "server-interval-min")
	if err := os.WriteFile(path, []byte(fmt.Sprintf("%d\n", mins)), 0600); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

// ListProjects returns all projects visible to the authenticated node's workspace.
func (c *Client) ListProjects(token string) ([]ProjectRecord, error) {
	status, raw, err := c.getJSON("/api/collections/projects/records?perPage=200", token)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("list projects: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Items []ProjectRecord `json:"items"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("list projects decode: %w", err)
	}
	return resp.Items, nil
}

// ProjectByKey finds the project matching key exactly (client-side match to avoid filter injection).
func (c *Client) ProjectByKey(token, key string) (*ProjectRecord, error) {
	items, err := c.ListProjects(token)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Key == key {
			p := items[i]
			return &p, nil
		}
	}
	return nil, nil
}

// RecentEvents returns up to limit recent events for projectID from the node's own sessions.
func (c *Client) RecentEvents(token, projectID string, limit int) ([]EventRecord, error) {
	if limit <= 0 {
		limit = 5
	}
	sStatus, sRaw, err := c.getJSON("/api/collections/sessions/records?perPage=200", token)
	if err != nil {
		return nil, err
	}
	if sStatus == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if sStatus < 200 || sStatus >= 300 {
		return nil, fmt.Errorf("list sessions: status %d: %s", sStatus, strings.TrimSpace(string(sRaw)))
	}
	var sResp struct {
		Items []struct {
			ID      string `json:"id"`
			Project string `json:"project"`
		} `json:"items"`
	}
	if err := json.Unmarshal(sRaw, &sResp); err != nil {
		return nil, fmt.Errorf("list sessions decode: %w", err)
	}
	sessSet := map[string]struct{}{}
	for _, s := range sResp.Items {
		if s.Project == projectID {
			sessSet[s.ID] = struct{}{}
		}
	}
	if len(sessSet) == 0 {
		return nil, nil
	}

	eStatus, eRaw, err := c.getJSON("/api/collections/events/records?perPage=200&sort=-at", token)
	if err != nil {
		return nil, err
	}
	if eStatus == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if eStatus < 200 || eStatus >= 300 {
		return nil, fmt.Errorf("list events: status %d: %s", eStatus, strings.TrimSpace(string(eRaw)))
	}
	var eResp struct {
		Items []EventRecord `json:"items"`
	}
	if err := json.Unmarshal(eRaw, &eResp); err != nil {
		return nil, fmt.Errorf("list events decode: %w", err)
	}

	out := make([]EventRecord, 0, limit)
	for _, ev := range eResp.Items {
		if _, ok := sessSet[ev.Session]; !ok {
			continue
		}
		out = append(out, ev)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// Lease fetches and leases up to limit queued control messages for a session.
func (c *Client) Lease(token, harnessSessionID, projectKey string, limit int) (*LeaseResult, error) {
	if limit <= 0 {
		limit = 5
	}
	return c.lease(token, map[string]any{
		"harness_session_id": harnessSessionID,
		"project_key":        projectKey,
		"limit":              limit,
	})
}

// LeaseAnswer takes only the answer to one question, for a hook that waits for
// it. While it keeps asking, the hub gives that answer to no one else.
func (c *Client) LeaseAnswer(token, harnessSessionID, projectKey, requestID string) (*LeaseResult, error) {
	return c.lease(token, map[string]any{
		"harness_session_id": harnessSessionID,
		"project_key":        projectKey,
		"request_id":         requestID,
	})
}

func (c *Client) lease(token string, body map[string]any) (*LeaseResult, error) {
	status, raw, err := c.postJSON("/api/cote/lease", token, body)
	if err != nil {
		return nil, err
	}
	if status == http.StatusUnauthorized {
		return nil, ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("lease: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var res LeaseResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("lease decode: %w", err)
	}
	return &res, nil
}

// Ack acknowledges leased messages using the matching lease generation.
func (c *Client) Ack(token string, messageIDs []string, leaseGen string) error {
	if len(messageIDs) == 0 {
		return nil
	}
	body := map[string]any{
		"message_ids": messageIDs,
		"lease_gen":   leaseGen,
	}
	status, raw, err := c.postJSON("/api/cote/ack", token, body)
	if err != nil {
		return err
	}
	if status == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return fmt.Errorf("ack: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	return nil
}

// ListSessions fetches active sessions via GET /api/cote/sessions.
// Accessible to owner JWTs (all workspaces, optional filter) or node tokens (own workspace).
func (c *Client) ListSessions(token, workspace string) ([]SessionSummary, error) {
	path := "/api/cote/sessions"
	if ws := strings.TrimSpace(workspace); ws != "" {
		path += "?workspace=" + url.QueryEscape(ws)
	}
	list, _, err := c.listSessions(path, token)
	return list, err
}

// ConsoleSessions lists sessions for `cote console` and tells the hub that a
// console is open. supported is false if the hub is too old for the console.
func (c *Client) ConsoleSessions(token string) (list []SessionSummary, supported bool, err error) {
	return c.listSessions("/api/cote/sessions?console=1", token)
}

func (c *Client) listSessions(path, token string) ([]SessionSummary, bool, error) {
	status, raw, err := c.getJSON(path, token)
	if err != nil {
		return nil, false, err
	}
	if status == http.StatusUnauthorized {
		return nil, false, ErrUnauthorized
	}
	if status < 200 || status >= 300 {
		return nil, false, fmt.Errorf("list sessions: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		Sessions []SessionSummary `json:"sessions"`
		Items    []SessionSummary `json:"items"`
		Console  int              `json:"console"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, false, fmt.Errorf("list sessions decode: %w", err)
	}
	if resp.Sessions != nil {
		return resp.Sessions, resp.Console > 0, nil
	}
	return resp.Items, resp.Console > 0, nil
}

// RedeemQRCode exchanges a single-use 8-char PC QR pairing code for an owner JWT
// via POST /api/cote/auth/qr/redeem.
func (c *Client) RedeemQRCode(code string) (token, email string, err error) {
	status, raw, err := c.redeemLogin("/api/cote/auth/qr/redeem", map[string]string{
		"code": strings.TrimSpace(code),
	})
	if err != nil {
		return "", "", err
	}
	if status == http.StatusUnauthorized {
		return "", "", fmt.Errorf("%w: invalid or expired pairing code", ErrUnauthorized)
	}
	if status == http.StatusTooManyRequests {
		return "", "", errors.New("pairing code locked out after too many failed attempts; generate a new code on the dashboard")
	}
	return parseLogin(status, raw)
}

// SendMessage sends an owner-only steering message via POST /api/cote/message.
func (c *Client) SendMessage(token, sessionID, kind, body string) (string, error) {
	return c.SendSignedMessage(token, signing.Envelope{
		SessionID: strings.TrimSpace(sessionID),
		Kind:      strings.TrimSpace(kind),
		Body:      strings.TrimSpace(body),
	})
}

// SendSignedMessage sends an owner-only steering message (with optional Ed25519 signature fields) via POST /api/cote/message.
func (c *Client) SendSignedMessage(token string, env signing.Envelope) (string, error) {
	status, raw, err := c.postJSON("/api/cote/message", token, messagePayload(env))
	if err != nil {
		return "", err
	}
	return parseMessageReply(status, raw)
}

// SendExpected sends a message only if the session is still in projectID with
// requestID as its open question ("" for none); otherwise ErrSessionChanged.
// With ErrNoReply the message may or may not have been queued. waiting says that
// the session waits for this answer, so it gets it at once.
func (c *Client) SendExpected(token string, env signing.Envelope, projectID, requestID string) (waiting bool, err error) {
	payload := messagePayload(env)
	payload["expect"] = map[string]string{"project_id": projectID, "request_id": requestID}
	if requestID != "" {
		payload["request_id"] = requestID
	}
	status, raw, err := c.postJSON("/api/cote/message", token, payload)
	if errors.Is(err, ErrHubMissingRoute) {
		return false, err
	}
	if err != nil || status >= http.StatusBadGateway {
		return false, fmt.Errorf("%w: %v", ErrNoReply, err)
	}
	if status == http.StatusConflict {
		return false, ErrSessionChanged
	}
	id, err := parseMessageReply(status, raw)
	if err != nil {
		return false, err
	}
	if id == "" { // not the hub's own reply, or only part of it
		return false, ErrNoReply
	}
	var reply struct {
		Waiting bool `json:"waiting"`
	}
	_ = json.Unmarshal(raw, &reply)
	return reply.Waiting, nil
}

func messagePayload(env signing.Envelope) map[string]any {
	payload := map[string]any{
		"session_id": strings.TrimSpace(env.SessionID),
		"kind":       strings.TrimSpace(env.Kind),
		"body":       strings.TrimSpace(env.Body),
	}
	if strings.TrimSpace(env.Choice) != "" {
		payload["choice"] = strings.TrimSpace(env.Choice)
	}
	if env.SigVersion == signing.VersionV1 && env.Signature != "" {
		payload["sig_version"] = env.SigVersion
		payload["sig_key_id"] = env.SigKeyID
		payload["sig_nonce"] = env.SigNonce
		payload["sig_at"] = env.SigAt
		payload["sig_expires"] = env.SigExpires
		payload["signature"] = env.Signature
	}
	return payload
}

func parseMessageReply(status int, raw []byte) (string, error) {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return "", fmt.Errorf("%w: owner authentication required", ErrUnauthorized)
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("send message: status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	var resp struct {
		ID        string `json:"id"`
		MessageID string `json:"message_id"`
	}
	_ = json.Unmarshal(raw, &resp)
	if resp.MessageID != "" {
		return resp.MessageID, nil
	}
	return resp.ID, nil
}

// SubscribeMessages connects to PocketBase SSE /api/realtime and invokes onWake
// whenever a "messages" event arrives. SSE is used strictly as a wake-up signal;
// message content is never parsed from the SSE stream.
func (c *Client) SubscribeMessages(ctx context.Context, token string, onWake func()) error {
	streamClient := &http.Client{}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := c.subscribeOnce(ctx, streamClient, token, onWake)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, ErrUnauthorized) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Second):
		}
	}
}

func (c *Client) subscribeOnce(ctx context.Context, streamClient *http.Client, token string, onWake func()) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/realtime", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	c.setTelemetryHeaders(req)

	resp, err := streamClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("realtime: status %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 16*1024), 256*1024)

	var eventName string
	var dataLines []string

	dispatchEvent := func() error {
		if eventName == "" && len(dataLines) == 0 {
			return nil
		}
		ev := eventName
		data := strings.Join(dataLines, "\n")
		eventName = ""
		dataLines = nil

		if ev == "PB_CONNECT" {
			var conn struct {
				ClientID string `json:"clientId"`
			}
			if err := json.Unmarshal([]byte(data), &conn); err != nil || conn.ClientID == "" {
				return fmt.Errorf("realtime connect decode: %w", err)
			}
			st, raw, err := c.postJSON("/api/realtime", token, map[string]any{
				"clientId":      conn.ClientID,
				"subscriptions": []string{"messages"},
			})
			if err != nil {
				return err
			}
			if st == http.StatusUnauthorized {
				return ErrUnauthorized
			}
			if st < 200 || st >= 300 {
				return fmt.Errorf("realtime subscribe: status %d: %s", st, strings.TrimSpace(string(raw)))
			}
			return nil
		}

		if ev == "messages" && onWake != nil {
			onWake()
		}
		return nil
	}

	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := dispatchEvent(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventName = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		} else if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimSpace(strings.TrimPrefix(line, "data:")))
		}
	}
	return scanner.Err()
}

func setAuthHeader(req *http.Request, token string) {
	if token == "" {
		return
	}
	if strings.HasPrefix(token, "cote_nt_") {
		req.Header.Set("X-Cote-Node-Token", token)
		return
	}
	req.Header.Set("Authorization", "Bearer "+token)
}

func (c *Client) setTelemetryHeaders(req *http.Request) {
	c.mu.Lock()
	mode := c.mode
	ver := c.cliVersion
	sigPol := c.signingPolicy
	install := c.installID
	c.mu.Unlock()
	if mode != "" {
		req.Header.Set("X-Cote-Mode", mode)
	}
	if ver != "" {
		req.Header.Set("X-Cote-Version", ver)
	}
	if sigPol != "" {
		req.Header.Set("X-Cote-Signed", sigPol)
	}
	if install != "" {
		req.Header.Set("X-Cote-Install", install)
	}
}

func (c *Client) getJSON(path, token string) (int, []byte, error) {
	req, err := http.NewRequest(http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Accept", "application/json")
	setAuthHeader(req, token)
	c.setTelemetryHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if missingHubRoute(path, resp.StatusCode, raw) {
		return resp.StatusCode, raw, ErrHubMissingRoute
	}
	return resp.StatusCode, raw, nil
}

func (c *Client) postJSON(path, token string, payload any) (int, []byte, error) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, c.baseURL+path, bytes.NewReader(encoded))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	setAuthHeader(req, token)
	c.setTelemetryHeaders(req)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if missingHubRoute(path, resp.StatusCode, raw) {
		return resp.StatusCode, raw, ErrHubMissingRoute
	}
	return resp.StatusCode, raw, nil
}

func tokenFilePath(nodeID string) string {
	safe := strings.ReplaceAll(nodeID, "/", "_")
	return filepath.Join(config.StateDir(), "token-"+safe)
}

func readCachedToken(nodeID string) (string, bool) {
	data, err := os.ReadFile(tokenFilePath(nodeID))
	if err != nil {
		return "", false
	}
	tok := strings.TrimSpace(string(data))
	if tok == "" {
		return "", false
	}
	return tok, true
}

func writeCachedToken(nodeID, tok string) error {
	dir := config.StateDir()
	tmp, err := os.CreateTemp(dir, "token-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.WriteString(tok); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, tokenFilePath(nodeID)); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func jwtValidFor(tok string, minRemaining time.Duration) bool {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return false
	}
	payloadBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Exp float64 `json:"exp"`
	}
	if err := json.Unmarshal(payloadBytes, &claims); err != nil || claims.Exp <= 0 {
		return false
	}
	expTime := time.Unix(int64(claims.Exp), 0)
	return time.Until(expTime) > minRemaining
}

// ErrHubMissingRoute means the hub has no such API route, which usually means it runs an older
// release than this CLI.
var ErrHubMissingRoute = errors.New("the hub does not have this API (it is probably older than this CLI): upgrade the hub deployment, or run `cote doctor` to compare versions")

// missingHubRoute reports whether a /api/cote/ response came from a hub without that route:
// PocketBase's generic 404 (no "error" field, unlike AgentCote's own errors) or, from hubs that
// predate the API 404 guard, the dashboard page served in its place.
func missingHubRoute(path string, status int, raw []byte) bool {
	if !strings.HasPrefix(path, "/api/cote/") {
		return false
	}
	body := bytes.TrimSpace(raw)
	switch status {
	case http.StatusOK: // an old hub serves the dashboard page for unknown GET routes
		return bytes.HasPrefix(body, []byte("<"))
	case http.StatusNotFound: // AgentCote's own 404s always carry an "error" field
		var e struct {
			Error *string `json:"error"`
		}
		return json.Unmarshal(body, &e) != nil || e.Error == nil
	}
	return false
}

// HubVersion returns the hub's release version from GET /api/cote/version.
func (c *Client) HubVersion() (string, error) {
	status, raw, err := c.getJSON("/api/cote/version", "")
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("hub version failed (%d)", status)
	}
	var v struct {
		ServerVersion string `json:"server_version"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return "", fmt.Errorf("hub version: %w", err)
	}
	return strings.TrimSpace(v.ServerVersion), nil
}
