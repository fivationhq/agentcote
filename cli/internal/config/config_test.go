package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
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

func TestConfigAcceptsMonitorAndControlRejectsInvalid(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)

	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Control mode is accepted in P2.
	ctrlCfg := Config{
		Default: "prod",
		Profiles: map[string]Profile{
			"prod": {
				HubURL:  "https://hub.example.com",
				ModeCap: ModeControl,
			},
		},
	}
	if err := ctrlCfg.Save(); err != nil {
		t.Fatalf("Save() should accept ModeCap=control: %v", err)
	}
	loadedCtrl, err := Load()
	if err != nil {
		t.Fatalf("Load() should accept ModeCap=control: %v", err)
	}
	cp, err := loadedCtrl.Active("")
	if err != nil || cp.ModeCap != ModeControl {
		t.Fatalf("Active() expected ModeCap=control, got (%+v, %v)", cp, err)
	}

	// Unknown mode is still rejected.
	bad := Config{
		Default: "prod",
		Profiles: map[string]Profile{
			"prod": {
				HubURL:  "https://hub.example.com",
				ModeCap: "root",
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
		t.Fatal("Load() should reject unknown ModeCap")
	}
	if _, err := bad.Active(""); err == nil {
		t.Fatal("Active() should reject unknown ModeCap")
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

func TestEnsureInstallationIDStable(t *testing.T) {
	cfg := &Config{}
	id, changed := cfg.EnsureInstallationID()
	if !changed || !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(id) {
		t.Fatalf("first call: id=%q changed=%v", id, changed)
	}
	id2, changed2 := cfg.EnsureInstallationID()
	if id2 != id || changed2 {
		t.Fatalf("second call: id=%q changed=%v", id2, changed2)
	}
}
