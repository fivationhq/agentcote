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
	ID            string `json:"id"`
	Room          string `json:"room"`
	Seq           int    `json:"seq"`
	SenderType    string `json:"sender_type"`
	SenderSession string `json:"sender_session,omitempty"`
	SenderProject string `json:"sender_project,omitempty"`
	SenderLabel   string `json:"sender_label"`
	Kind          string `json:"kind"`
	Body          string `json:"body"`
	Status        string `json:"status"`
	At            string `json:"at"`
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

// ChatSend posts a message (note, ask, or answer) to a collaboration room.
func (c *Client) ChatSend(token, room, projectKey, sessionID, kind, body string) (*ChatSendResult, error) {
	payload := map[string]any{
		"room":        room,
		"project_key": projectKey,
		"kind":        kind,
		"body":        body,
	}
	if sessionID != "" {
		payload["session_id"] = sessionID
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
