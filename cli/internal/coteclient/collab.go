package coteclient

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
)

// ChatRoom represents a workspace collaboration room visible to a node.
type ChatRoom struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	Policy      string `json:"policy"`
	LastSeq     int    `json:"last_seq"`
	TurnBudget  int    `json:"turn_budget"`
	TurnsUsed   int    `json:"turns_used"`
	LastReadSeq int    `json:"last_read_seq"`
	Unread      int    `json:"unread"`
}

// ChatMessage represents a single room message.
type ChatMessage struct {
	ID               string   `json:"id"`
	Room             string   `json:"room"`
	Seq              int      `json:"seq"`
	SenderType       string   `json:"sender_type"`
	SenderSession    string   `json:"sender_session,omitempty"`
	SenderProject    string   `json:"sender_project,omitempty"`
	SenderLabel      string   `json:"sender_label"`
	Mentions         []string `json:"mentions,omitempty"`
	Kind             string   `json:"kind"`
	Body             string   `json:"body"`
	Status           string   `json:"status"`
	ActionStatus     string   `json:"action_status,omitempty"`
	ClaimedBySession string   `json:"claimed_by_session,omitempty"`
	ClaimedByLabel   string   `json:"claimed_by_label,omitempty"`
	SigVersion       string   `json:"sig_version,omitempty"`
	SigKeyID         string   `json:"sig_key_id,omitempty"`
	SigNonce         string   `json:"sig_nonce,omitempty"`
	SigAt            int64    `json:"sig_at,omitempty"`
	SigExpires       int64    `json:"sig_expires,omitempty"`
	Signature        string   `json:"signature,omitempty"`
	At               string   `json:"at"`
}

// ChatMember describes a member of a dm or group chatroom.
type ChatMember struct {
	ID           string `json:"id"`
	ProjectID    string `json:"project_id"`
	ProjectTitle string `json:"project_title"`
	Harness      string `json:"harness"`
	SessionID    string `json:"session_id,omitempty"`
	Label        string `json:"label"`
}

// MemoryEntry describes a published workspace memory entry.
type MemoryEntry struct {
	ID            string `json:"id"`
	Key           string `json:"key"`
	Category      string `json:"category"`
	Body          string `json:"body"`
	OwnerVerified bool   `json:"owner_verified"`
	Status        string `json:"status"`
	UpdatedAt     string `json:"updated_at"`
}

// Claim describes an active advisory resource claim.
type Claim struct {
	ID           string `json:"id"`
	ProjectID    string `json:"project_id,omitempty"`
	ProjectKey   string `json:"project_key,omitempty"`
	ProjectTitle string `json:"project_title,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	Resource     string `json:"resource"`
	Note         string `json:"note,omitempty"`
	HolderLabel  string `json:"holder_label"`
	ExpiresAt    string `json:"expires_at"`
	IsMine       bool   `json:"is_mine,omitempty"`
}

// ChatMessagesResult is returned by GET /api/cote/chat/messages.
type ChatMessagesResult struct {
	Room        ChatRoom      `json:"room"`
	LastReadSeq int           `json:"last_read_seq"`
	Messages    []ChatMessage `json:"messages"`
}

// ChatSendResult is returned by POST /api/cote/chat/send.
type ChatSendResult struct {
	OK         bool        `json:"ok"`
	Message    ChatMessage `json:"message"`
	AutoPaused bool        `json:"auto_paused"`
}

// PeerSession describes an active/idle non-isolated peer in the same workspace.
type PeerSession struct {
	SessionID    string `json:"session_id"`
	ProjectID    string `json:"project_id"`
	ProjectKey   string `json:"project_key"`
	ProjectTitle string `json:"project_title"`
	NodeID       string `json:"node_id"`
	Machine      string `json:"machine"`
	Harness      string `json:"harness"`
	State        string `json:"state"`
	LastStatus   string `json:"last_status,omitempty"`
	LastEventAt  string `json:"last_event_at"`
	IsSelf       bool   `json:"is_self"`
}

// ChatRooms lists accessible collaboration rooms and unread counts for the current session.
func (c *Client) ChatRooms(token, projectKey, sessionID string) ([]ChatRoom, error) {
	q := url.Values{}
	q.Set("project_key", projectKey)
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	status, raw, err := c.getJSON("/api/cote/chat/rooms?"+q.Encode(), token)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("chat rooms failed (%d): %s", status, string(raw))
	}
	var res struct {
		Rooms []ChatRoom `json:"rooms"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Rooms, nil
}

// ChatMessages reads published messages in a room, optionally advancing the node's read cursor.
func (c *Client) ChatMessages(token, room, projectKey, sessionID string, since int, unreadOnly, ackRead bool, limit int) (*ChatMessagesResult, error) {
	q := url.Values{}
	q.Set("room", room)
	q.Set("project_key", projectKey)
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	if unreadOnly {
		q.Set("unread", "1")
	} else if since > 0 {
		q.Set("since", strconv.Itoa(since))
	}
	if ackRead {
		q.Set("ack_read", "1")
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	status, raw, err := c.getJSON("/api/cote/chat/messages?"+q.Encode(), token)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("chat messages failed (%d): %s", status, string(raw))
	}
	var res ChatMessagesResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ChatSend posts a message (note, ask, answer, handoff, review, or action) to a collaboration room.
func (c *Client) ChatSend(token, room, projectKey, sessionID, kind, body string, mentions ...string) (*ChatSendResult, error) {
	payload := map[string]any{
		"room":        room,
		"project_key": projectKey,
		"kind":        kind,
		"body":        body,
	}
	if sessionID != "" {
		payload["session_id"] = sessionID
	}
	if len(mentions) > 0 {
		payload["mentions"] = mentions
	}
	status, raw, err := c.postJSON("/api/cote/chat/send", token, payload)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("chat send failed (%d): %s", status, string(raw))
	}
	var res ChatSendResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

// ChatMembers lists members of an accessible room.
func (c *Client) ChatMembers(token, room, projectKey, sessionID string) ([]ChatMember, error) {
	q := url.Values{}
	q.Set("room", room)
	q.Set("project_key", projectKey)
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	status, raw, err := c.getJSON("/api/cote/chat/members?"+q.Encode(), token)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("chat members failed (%d): %s", status, string(raw))
	}
	var res struct {
		Members []ChatMember `json:"members"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Members, nil
}

// ChatAction updates an approved action/handoff/review card (claim, done, or cancel).
// ChatAction views or changes an action card. For a change, expectedBody is the card text the
// caller verified; the hub refuses the change if the card no longer has that text.
func (c *Client) ChatAction(token, messageID, projectKey, sessionID, action, expectedBody string) (*ChatMessage, error) {
	payload := map[string]any{
		"message_id":  messageID,
		"project_key": projectKey,
		"action":      action,
	}
	if action != "view" {
		payload["expected_body"] = expectedBody
	}
	if sessionID != "" {
		payload["session_id"] = sessionID
	}
	status, raw, err := c.postJSON("/api/cote/chat/action", token, payload)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("chat action failed (%d): %s", status, string(raw))
	}
	var res struct {
		Message ChatMessage `json:"message"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res.Message, nil
}

// MemoryList fetches published workspace memory entries.
func (c *Client) MemoryList(token, projectKey, sessionID, filterKey string) ([]MemoryEntry, error) {
	q := url.Values{}
	q.Set("project_key", projectKey)
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	if filterKey != "" {
		q.Set("key", filterKey)
	}
	status, raw, err := c.getJSON("/api/cote/memory?"+q.Encode(), token)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("memory list failed (%d): %s", status, string(raw))
	}
	var res struct {
		Entries []MemoryEntry `json:"entries"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Entries, nil
}

// MemoryPropose proposes a workspace memory entry (saved as unverified/proposed).
func (c *Client) MemoryPropose(token, projectKey, sessionID, key, category, body string) (*MemoryEntry, error) {
	payload := map[string]any{
		"project_key": projectKey,
		"key":         key,
		"category":    category,
		"body":        body,
	}
	if sessionID != "" {
		payload["session_id"] = sessionID
	}
	status, raw, err := c.postJSON("/api/cote/memory/propose", token, payload)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("memory propose failed (%d): %s", status, string(raw))
	}
	var res struct {
		Entry MemoryEntry `json:"entry"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res.Entry, nil
}

// ClaimsList lists active non-expired advisory claims in the workspace.
func (c *Client) ClaimsList(token, projectKey, sessionID string) ([]Claim, error) {
	q := url.Values{}
	q.Set("project_key", projectKey)
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	status, raw, err := c.getJSON("/api/cote/claims?"+q.Encode(), token)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("claims list failed (%d): %s", status, string(raw))
	}
	var res struct {
		Claims []Claim `json:"claims"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Claims, nil
}

// ClaimAcquire acquires or renews an advisory TTL claim on (project, resource).
func (c *Client) ClaimAcquire(token, projectKey, sessionID, resource, note string, ttlMin int) (*Claim, error) {
	payload := map[string]any{
		"project_key": projectKey,
		"resource":    resource,
		"note":        note,
		"ttl_min":     ttlMin,
	}
	if sessionID != "" {
		payload["session_id"] = sessionID
	}
	status, raw, err := c.postJSON("/api/cote/claim", token, payload)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("claim failed (%d): %s", status, string(raw))
	}
	var res struct {
		Claim Claim `json:"claim"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return &res.Claim, nil
}

// ClaimRelease releases an advisory claim held by this session.
func (c *Client) ClaimRelease(token, projectKey, sessionID, resource string) (int, error) {
	payload := map[string]any{
		"project_key": projectKey,
		"resource":    resource,
	}
	if sessionID != "" {
		payload["session_id"] = sessionID
	}
	status, raw, err := c.postJSON("/api/cote/claim/release", token, payload)
	if err != nil {
		return 0, err
	}
	if status != 200 {
		return 0, fmt.Errorf("claim release failed (%d): %s", status, string(raw))
	}
	var res struct {
		Released int `json:"released"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return 0, err
	}
	return res.Released, nil
}

// Peers lists non-isolated active/idle peer sessions in the same workspace.
func (c *Client) Peers(token, projectKey, sessionID string) ([]PeerSession, error) {
	q := url.Values{}
	q.Set("project_key", projectKey)
	if sessionID != "" {
		q.Set("session_id", sessionID)
	}
	status, raw, err := c.getJSON("/api/cote/peers?"+q.Encode(), token)
	if err != nil {
		return nil, err
	}
	if status != 200 {
		return nil, fmt.Errorf("peers failed (%d): %s", status, string(raw))
	}
	var res struct {
		Peers []PeerSession `json:"peers"`
	}
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, err
	}
	return res.Peers, nil
}
