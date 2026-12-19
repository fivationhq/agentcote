package cmd

import (
	"testing"

	"agentcote/cli/internal/coteclient"
)

func TestFormatLeasedAnswerNamesQuestion(t *testing.T) {
	for _, tc := range []struct {
		name string
		msg  coteclient.LeasedMessage
		want string
	}{
		{"answer with question", coteclient.LeasedMessage{Kind: "answer", Choice: "Yes", Body: "Yes", Question: "Use the\nheld-out \x1b[2Jsplit?"},
			"[AgentCote — Owner answer]\nYour earlier question was: \"Use the held-out split?\"\nChoice: Yes\nYes"},
		{"answer without question", coteclient.LeasedMessage{Kind: "answer", Body: "Yes"}, "[AgentCote — Owner answer]\nYes"},
		{"instruction", coteclient.LeasedMessage{Kind: "instruct", Body: "Go on"}, "[AgentCote — Owner instruction]\nGo on"},
	} {
		if got := formatLeasedMessages([]coteclient.LeasedMessage{tc.msg}); got != tc.want {
			t.Errorf("%s:\ngot  %q\nwant %q", tc.name, got, tc.want)
		}
	}
}
