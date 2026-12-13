package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigFileMode0600(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("XDG_STATE_HOME", filepath.Join(tmp, "state"))

	cfg := &Config{
		Default: "prod",
		Profiles: map[string]Profile{
			"prod": {
				HubURL:  "https://hub.example.com",
				ModeCap: "monitor",
				Nodes: map[string]NodeRef{
					"claude-code/ws-1": {
						NodeID:        "node-1",
						Identity:      "node-1@nodes.local",
						WorkspaceID:   "ws-1",
						WorkspaceName: "Acme",
					},
				},
			},
		},
	}

	if err := cfg.Save(); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	cfgPath := filepath.Join(ConfigDir(), "config.json")
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatalf("stat config.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected mode 0600, got %04o", perm)
	}

	loaded, err := Load()
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	p, err := loaded.Active("")
	if err != nil {
		t.Fatalf("Active() failed: %v", err)
	}
	if p.HubURL != "https://hub.example.com" {
		t.Fatalf("expected HubURL https://hub.example.com, got %q", p.HubURL)
	}
	if p.ModeCap != "monitor" {
		t.Fatalf("expected ModeCap monitor, got %q", p.ModeCap)
	}
	node, ok := p.FindNode("claude-code", "Acme")
	if !ok || node.NodeID != "node-1" {
		t.Fatalf("FindNode failed: ok=%v node=%+v", ok, node)
	}

	stateDir := StateDir()
	sinfo, err := os.Stat(stateDir)
	if err != nil {
		t.Fatalf("stat StateDir: %v", err)
	}
	if perm := sinfo.Mode().Perm(); perm != 0700 {
		t.Fatalf("expected StateDir mode 0700, got %04o", perm)
	}
}

func TestConfigRejectsControlModeInP0(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	bad := Config{
		Default: "prod",
		Profiles: map[string]Profile{
			"prod": {
				HubURL:  "https://hub.example.com",
				ModeCap: "control",
			},
		},
	}
	data, err := json.Marshal(bad)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"), data, 0600); err != nil {
		t.Fatalf("write: %v", err)
	}

	if _, err := Load(); err == nil {
		t.Fatal("Load() should reject ModeCap=control in P0")
	}

	// Also verify Active() rejects ModeCap="control" on an in-memory Config.
	if _, err := bad.Active(""); err == nil {
		t.Fatal("Active() should reject ModeCap=control in P0")
	}

	// Empty ModeCap should be normalized to "monitor".
	emptyMode := Config{
		Default: "prod",
		Profiles: map[string]Profile{
			"prod": {
				HubURL:  "https://hub.example.com",
				ModeCap: "",
			},
		},
	}
	p, err := emptyMode.Active("")
	if err != nil {
		t.Fatalf("Active() rejected empty ModeCap: %v", err)
	}
	if p.ModeCap != "monitor" {
		t.Fatalf("expected normalized ModeCap monitor, got %q", p.ModeCap)
	}
}
