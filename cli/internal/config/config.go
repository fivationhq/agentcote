package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	ModeMonitor = "monitor"
	ModeControl = "control"

	CollabOff  = "off"
	CollabInfo = "info"
	CollabAct  = "act"
)

// Config holds all CLI profiles and the default profile name.
type Config struct {
	Profiles   map[string]Profile `json:"profiles"`
	Default    string             `json:"default"`
	AutoUpdate bool               `json:"auto_update,omitempty"`
	Debug      bool               `json:"debug,omitempty"`

	InstallationID string `json:"installation_id,omitempty"`
}

// EnsureInstallationID returns the persistent installation ID, generating one
// (32 lowercase hex chars) when empty. changed reports whether it was generated.
func (c *Config) EnsureInstallationID() (id string, changed bool) {
	if c.InstallationID != "" {
		return c.InstallationID, false
	}
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", false
	}
	c.InstallationID = hex.EncodeToString(b)
	return c.InstallationID, true
}

// IsDebugEnabled reports whether CLI debug logging is active via COTE_DEBUG
// (1/true) or cfg.Debug.
func IsDebugEnabled(cfg *Config) bool {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv("COTE_DEBUG"))); v == "1" || v == "true" {
		return true
	}
	return cfg != nil && cfg.Debug
}

// Profile describes a single hub target and its enrolled nodes.
type Profile struct {
	HubURL    string `json:"hub_url"`
	ModeCap   string `json:"mode_cap"`
	CollabCap string `json:"collab_cap,omitempty"`
	// HubWorkInline turns off the default advice to handle hub work in a subagent or background job.
	HubWorkInline        bool               `json:"hub_work_inline,omitempty"`
	OwnerPubKey          string             `json:"owner_pub_key,omitempty"`
	OwnerKeyID           string             `json:"owner_key_id,omitempty"`
	RequireSignedControl bool               `json:"require_signed_control,omitempty"`
	Nodes                map[string]NodeRef `json:"nodes,omitempty"`
}

// SigningPolicy returns the telemetry label for this profile's control signing state:
// "required", "pinned", or "off".
func (p *Profile) SigningPolicy() string {
	if p == nil {
		return "off"
	}
	if p.RequireSignedControl {
		return "required"
	}
	if strings.TrimSpace(p.OwnerPubKey) != "" {
		return "pinned"
	}
	return "off"
}

// NodeRef identifies an enrolled node for a (harness, workspace) pair.
type NodeRef struct {
	NodeID        string `json:"node_id"`
	Identity      string `json:"identity"`
	WorkspaceID   string `json:"workspace_id"`
	WorkspaceName string `json:"workspace_name"`
}

// ConfigDir returns $XDG_CONFIG_HOME/agentcote, %APPDATA%\agentcote on Windows,
// or ~/.config/agentcote on Unix.
func ConfigDir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "agentcote")
	}
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			return filepath.Join(appData, "agentcote")
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".", ".config", "agentcote")
	}
	return filepath.Join(home, ".config", "agentcote")
}

// StateDir returns $XDG_STATE_HOME/agentcote, %LOCALAPPDATA%\agentcote on Windows,
// or ~/.local/state/agentcote on Unix, ensuring the directory exists with mode 0700.
func StateDir() string {
	var dir string
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		dir = filepath.Join(xdg, "agentcote")
	} else if runtime.GOOS == "windows" && os.Getenv("LOCALAPPDATA") != "" {
		dir = filepath.Join(os.Getenv("LOCALAPPDATA"), "agentcote")
	} else {
		home, err := os.UserHomeDir()
		if err != nil {
			dir = filepath.Join(".", ".local", "state", "agentcote")
		} else {
			dir = filepath.Join(home, ".local", "state", "agentcote")
		}
	}
	_ = os.MkdirAll(dir, 0700)
	_ = os.Chmod(dir, 0700)
	return dir
}

func normalizeModeCap(mode string) (string, error) {
	switch mode {
	case "", ModeMonitor:
		return ModeMonitor, nil
	case ModeControl:
		return ModeControl, nil
	default:
		return "", fmt.Errorf("invalid mode_cap %q: expected %q or %q", mode, ModeMonitor, ModeControl)
	}
}

func normalizeCollabCap(level string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(level)) {
	case "", CollabOff:
		return CollabOff, nil
	case CollabInfo:
		return CollabInfo, nil
	case CollabAct:
		return CollabAct, nil
	default:
		return "", fmt.Errorf("invalid collab_cap %q: expected %q, %q, or %q", level, CollabOff, CollabInfo, CollabAct)
	}
}

// Load reads config.json from ConfigDir. If the file does not exist, an empty
// Config is returned. Any profile with a ModeCap other than "" or "monitor" is rejected.
func Load() (*Config, error) {
	path := filepath.Join(ConfigDir(), "config.json")
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &Config{Profiles: map[string]Profile{}}, nil
		}
		return nil, err
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}
	if cfg.Profiles == nil {
		cfg.Profiles = map[string]Profile{}
	}
	for name, p := range cfg.Profiles {
		mode, err := normalizeModeCap(p.ModeCap)
		if err != nil {
			return nil, fmt.Errorf("profile %q: %w", name, err)
		}
		p.ModeCap = mode
		collab, err := normalizeCollabCap(p.CollabCap)
		if err != nil {
			return nil, fmt.Errorf("profile %q: %w", name, err)
		}
		p.CollabCap = collab
		if p.Nodes == nil {
			p.Nodes = map[string]NodeRef{}
		}
		cfg.Profiles[name] = p
	}
	return &cfg, nil
}

// Save atomically writes config.json with file mode 0600.
func (c *Config) Save() error {
	if c.Profiles == nil {
		c.Profiles = map[string]Profile{}
	}
	for name, p := range c.Profiles {
		mode, err := normalizeModeCap(p.ModeCap)
		if err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
		p.ModeCap = mode
		collab, err := normalizeCollabCap(p.CollabCap)
		if err != nil {
			return fmt.Errorf("profile %q: %w", name, err)
		}
		p.CollabCap = collab
		c.Profiles[name] = p
	}

	dir := ConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}

	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, "config-*.tmp")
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
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	if err := os.Rename(tmpPath, filepath.Join(dir, "config.json")); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// Active returns the selected profile (profileFlag, else Default, else sole profile).
// It validates and normalizes ModeCap.
func (c *Config) Active(profileFlag string) (*Profile, error) {
	if c == nil || len(c.Profiles) == 0 {
		return nil, errors.New("no AgentCote profile configured; run `cote login --url <url>`")
	}

	name := profileFlag
	if name == "" {
		name = c.Default
	}
	if name == "" && len(c.Profiles) == 1 {
		for k := range c.Profiles {
			name = k
		}
	}
	if name == "" {
		return nil, errors.New("no default profile set; pass --profile")
	}

	p, ok := c.Profiles[name]
	if !ok {
		return nil, fmt.Errorf("profile %q not found", name)
	}
	mode, err := normalizeModeCap(p.ModeCap)
	if err != nil {
		return nil, fmt.Errorf("profile %q: %w", name, err)
	}
	p.ModeCap = mode
	if p.Nodes == nil {
		p.Nodes = map[string]NodeRef{}
	}
	return &p, nil
}

// FindNode looks up a NodeRef for the given harness and workspace name.
func (p *Profile) FindNode(harness, workspaceName string) (NodeRef, bool) {
	if p == nil || len(p.Nodes) == 0 {
		return NodeRef{}, false
	}
	prefix := harness + "/"
	// Exact workspace name match first.
	for k, ref := range p.Nodes {
		if strings.HasPrefix(k, prefix) && ref.WorkspaceName == workspaceName {
			return ref, true
		}
	}
	// Case-insensitive fallback.
	for k, ref := range p.Nodes {
		if strings.HasPrefix(k, prefix) && strings.EqualFold(ref.WorkspaceName, workspaceName) {
			return ref, true
		}
	}
	return NodeRef{}, false
}
