package coteclient

import "testing"

func TestMissingHubRoute(t *testing.T) {
	cases := []struct {
		path   string
		status int
		body   string
		want   bool
	}{
		{"/api/cote/resources", 404, `{"data":{},"message":"The requested resource wasn't found.","status":404}`, true},
		{"/api/cote/chat/rooms", 200, "<!doctype html><html>", true},
		{"/api/cote/chat/action", 404, `{"error":"message_not_found"}`, false},
		{"/api/cote/resources", 200, `{"accounts":[]}`, false},
		{"/api/collections/x/records", 404, `{"message":"x"}`, false},
		{"/api/cote/resources", 404, "404 page not found", true},
		{"/api/cote/resources", 502, "<html>Bad Gateway</html>", false},
		{"/api/cote/resources", 401, "<html>login</html>", false},
	}
	for _, c := range cases {
		if got := missingHubRoute(c.path, c.status, []byte(c.body)); got != c.want {
			t.Fatalf("%s %d %q: got %v", c.path, c.status, c.body, got)
		}
	}
}
