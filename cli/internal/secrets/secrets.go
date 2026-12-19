package secrets

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"agentcote/cli/internal/config"
)

const keychainService = "agentcote"

func useFileBackend() bool {
	backend := os.Getenv("COTE_SECRETS_BACKEND")
	if backend == "" {
		backend = os.Getenv("HUB_SECRETS_BACKEND")
	}
	if strings.EqualFold(backend, "file") {
		return true
	}
	return runtime.GOOS != "darwin"
}

// Store saves a secret under id.
func Store(id, secret string) error {
	if id == "" {
		return errors.New("secret id is required")
	}
	if useFileBackend() {
		return fileStore(id, secret)
	}
	cmd := exec.Command("security", "add-generic-password", "-U", "-s", keychainService, "-a", id, "-w", secret)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain store: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// Load retrieves a secret by id.
func Load(id string) (string, error) {
	if id == "" {
		return "", errors.New("secret id is required")
	}
	if useFileBackend() {
		return fileLoad(id)
	}
	cmd := exec.Command("security", "find-generic-password", "-s", keychainService, "-a", id, "-w")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("keychain load: %w", err)
	}
	return strings.TrimRight(out.String(), "\r\n"), nil
}

// Delete removes a secret by id. An id that isn't there is not an error.
func Delete(id string) error {
	if id == "" {
		return errors.New("secret id is required")
	}
	if useFileBackend() {
		return fileDelete(id)
	}
	cmd := exec.Command("security", "delete-generic-password", "-s", keychainService, "-a", id)
	if out, err := cmd.CombinedOutput(); err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 44 { // errSecItemNotFound: nothing to delete
			return nil
		}
		return fmt.Errorf("keychain delete: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func secretsFilePath() string {
	return filepath.Join(config.ConfigDir(), "secrets.json")
}

func readSecretsMap() (map[string]string, error) {
	data, err := os.ReadFile(secretsFilePath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	m := map[string]string{}
	if len(bytes.TrimSpace(data)) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func writeSecretsMap(m map[string]string) error {
	dir := config.ConfigDir()
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	tmp, err := os.CreateTemp(dir, "secrets-*.tmp")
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
	if err := os.Rename(tmpPath, secretsFilePath()); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func fileStore(id, secret string) error {
	m, err := readSecretsMap()
	if err != nil {
		return err
	}
	m[id] = secret
	return writeSecretsMap(m)
}

func fileLoad(id string) (string, error) {
	m, err := readSecretsMap()
	if err != nil {
		return "", err
	}
	val, ok := m[id]
	if !ok {
		return "", fmt.Errorf("secret %q: %w", id, os.ErrNotExist)
	}
	return val, nil
}

func fileDelete(id string) error {
	m, err := readSecretsMap()
	if err != nil {
		return err
	}
	delete(m, id)
	return writeSecretsMap(m)
}
