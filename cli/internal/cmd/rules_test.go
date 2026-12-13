package cmd

import (
	"bytes"
	"strings"
	"testing"

	"agentcote/cli/internal/rules"
)

func TestRulesInitAddList(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())

	var stdout, stderr bytes.Buffer
	if code := RunRules([]string{"init", "--workspace", "ask"}, &stdout, &stderr); code != 0 {
		t.Fatalf("rules init failed (%d): %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunRules([]string{"add", "--match", "github.com/acme/*", "--workspace", "Acme"}, &stdout, &stderr); code != 0 {
		t.Fatalf("rules add failed (%d): %s", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if code := RunRules([]string{"list"}, &stdout, &stderr); code != 0 {
		t.Fatalf("rules list failed (%d): %s", code, stderr.String())
	}
	listOut := stdout.String()
	acmeIdx := strings.Index(listOut, "github.com/acme/*")
	starIdx := strings.Index(listOut, "ask")
	if acmeIdx < 0 || starIdx < 0 || acmeIdx > starIdx {
		t.Fatalf("expected github.com/acme/* before catch-all ask rule, got:\n%s", listOut)
	}

	loaded, err := rules.LoadDefault()
	if err != nil {
		t.Fatalf("LoadDefault: %v", err)
	}
	if ws, ok := rules.Resolve(loaded, "/tmp/demo-api", "github.com/acme/demo-api"); !ok || ws != "Acme" {
		t.Fatalf("expected Acme, got (%q, %v)", ws, ok)
	}
	if ws, ok := rules.Resolve(loaded, "/tmp/other", ""); ok || ws != "" {
		t.Fatalf("expected ask (\"\", false), got (%q, %v)", ws, ok)
	}
}
