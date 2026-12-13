package rules

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRulesFirstMatchWins(t *testing.T) {
	r := []Rule{
		{Match: "*/Work Drive/*", Workspace: "Acme"},
		{Match: "github.com/globex/*", Workspace: "Globex"},
		{Match: "*", Workspace: "Personal"},
	}

	ws, ok := Resolve(r, "/Users/demo/Work Drive/demo-api", "")
	if !ok || ws != "Acme" {
		t.Fatalf("expected Acme, got (%q, %v)", ws, ok)
	}

	ws, ok = Resolve(r, "/Users/demo/src/demo-svc", "github.com/globex/demo-svc")
	if !ok || ws != "Globex" {
		t.Fatalf("expected Globex, got (%q, %v)", ws, ok)
	}

	ws, ok = Resolve(r, "/Users/demo/notes/demo-notes", "")
	if !ok || ws != "Personal" {
		t.Fatalf("expected Personal, got (%q, %v)", ws, ok)
	}

	// Verify YAML loading works with top-level list.
	tmp := t.TempDir()
	yamlPath := filepath.Join(tmp, "rules.yaml")
	content := "- match: \"*/Work Drive/*\"\n  workspace: Acme\n- match: \"*\"\n  workspace: Personal\n"
	if err := os.WriteFile(yamlPath, []byte(content), 0600); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	loaded, err := Load(yamlPath)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if len(loaded) != 2 || loaded[0].Workspace != "Acme" || loaded[1].Workspace != "Personal" {
		t.Fatalf("unexpected loaded rules: %+v", loaded)
	}
}

func TestRulesAsk(t *testing.T) {
	r := []Rule{
		{Match: "*/Work Drive/*", Workspace: "Acme"},
		{Match: "*", Workspace: "ask"},
	}

	ws, ok := Resolve(r, "/Users/demo/other/demo-app", "")
	if ok || ws != "" {
		t.Fatalf("expected (\"\", false) for ask rule, got (%q, %v)", ws, ok)
	}

	// Case-insensitive ask.
	rUpper := []Rule{{Match: "*", Workspace: "ASK"}}
	if ws, ok := Resolve(rUpper, "/tmp/demo", ""); ok || ws != "" {
		t.Fatalf("expected (\"\", false) for ASK rule, got (%q, %v)", ws, ok)
	}

	// No matching rule.
	rNone := []Rule{{Match: "*/Initech/*", Workspace: "Initech"}}
	if ws, ok := Resolve(rNone, "/tmp/demo", ""); ok || ws != "" {
		t.Fatalf("expected (\"\", false) for no match, got (%q, %v)", ws, ok)
	}
}

func TestRulesIgnore(t *testing.T) {
	r := []Rule{
		{Match: "github.com/acme/demo-secret", Workspace: "ignore"},
		{Match: "github.com/acme/*", Workspace: "Acme"},
		{Match: "*", Workspace: "Personal"},
	}

	if ws, ok := Resolve(r, "/Users/demo/src/demo-secret", "github.com/acme/demo-secret"); ok || ws != "" {
		t.Fatalf("expected ignored repo to return (\"\", false), got (%q, %v)", ws, ok)
	}
	if ws, status := ResolveDetailed(r, "/Users/demo/src/demo-secret", "github.com/acme/demo-secret"); status != StatusIgnore || ws != "" {
		t.Fatalf("expected StatusIgnore, got (%q, %q)", ws, status)
	}
	if ws, status := ResolveDetailed(r, "/Users/demo/src/demo-api", "github.com/acme/demo-api"); status != StatusMatched || ws != "Acme" {
		t.Fatalf("expected Acme/StatusMatched, got (%q, %q)", ws, status)
	}
	rUpper := []Rule{{Match: "/tmp/ignored", Workspace: "IGNORE"}}
	if _, status := ResolveDetailed(rUpper, "/tmp/ignored", ""); status != StatusIgnore {
		t.Fatalf("expected case-insensitive IGNORE to return StatusIgnore, got %q", status)
	}
}

func TestRulesModeOverrideAndEffectiveMode(t *testing.T) {
	r := []Rule{
		{Match: "github.com/acme/sandbox", Workspace: "Acme", Mode: "control"},
		{Match: "github.com/acme/*", Workspace: "Acme", Mode: "monitor"},
		{Match: "*", Workspace: "Personal"},
	}

	ws, st, mode := ResolveMatch(r, "", "github.com/acme/sandbox")
	if ws != "Acme" || st != StatusMatched || mode != "control" {
		t.Fatalf("unexpected match: ws=%q st=%q mode=%q", ws, st, mode)
	}
	if eff := EffectiveMode(mode, "monitor"); eff != "control" {
		t.Fatalf("expected effective control, got %q", eff)
	}

	_, _, mode = ResolveMatch(r, "", "github.com/acme/prod")
	if eff := EffectiveMode(mode, "control"); eff != "monitor" {
		t.Fatalf("expected effective monitor, got %q", eff)
	}

	_, _, mode = ResolveMatch(r, "/tmp/other", "")
	if mode != "" || EffectiveMode(mode, "control") != "control" {
		t.Fatalf("expected fallback to profile mode control, got mode=%q eff=%q", mode, EffectiveMode(mode, "control"))
	}
}
