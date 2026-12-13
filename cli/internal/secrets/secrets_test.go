package secrets

import (
	"os"
	"path/filepath"
	"testing"

	"agentcote/cli/internal/config"
)

func TestSecretsFileFallback0600(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("COTE_SECRETS_BACKEND", "file")

	const id = "claude-code/node-1"
	const secret = "demo-secret-value-40chars-xxxxxxxxxxxxxx"

	if err := Store(id, secret); err != nil {
		t.Fatalf("Store() failed: %v", err)
	}

	secretsPath := filepath.Join(config.ConfigDir(), "secrets.json")
	info, err := os.Stat(secretsPath)
	if err != nil {
		t.Fatalf("stat secrets.json: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0600 {
		t.Fatalf("expected secrets.json mode 0600, got %04o", perm)
	}

	got, err := Load(id)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}
	if got != secret {
		t.Fatalf("Load() = %q, want %q", got, secret)
	}

	if err := Delete(id); err != nil {
		t.Fatalf("Delete() failed: %v", err)
	}

	if _, err := Load(id); err == nil {
		t.Fatal("Load() after Delete() should return an error")
	}
}
