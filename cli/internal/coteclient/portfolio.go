package coteclient

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// ErrProjectNotOnHub means the node's workspace has no project with that key.
var ErrProjectNotOnHub = errors.New("project is not on the hub")

// ProposeOutcome suggests a state (paused, dropped or done) for a project. Only the owner can apply it.
func (c *Client) ProposeOutcome(token, projectKey, state, reason, note string) error {
	status, raw, err := c.postJSON("/api/cote/portfolio/propose", token, map[string]string{
		"project_key": projectKey, "state": state, "reason": reason, "note": note,
	})
	switch {
	case err != nil:
		return err
	case status == http.StatusUnauthorized:
		return ErrUnauthorized
	case status == http.StatusNotFound:
		return ErrProjectNotOnHub
	case status != http.StatusOK:
		return fmt.Errorf("status %d: %s", status, strings.TrimSpace(string(raw)))
	}
	return nil
}
