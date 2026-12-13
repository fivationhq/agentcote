package projectkey

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func initGitRepo(t *testing.T, dir string, remote string) {
	t.Helper()
	run := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}
	run("init")
	if remote != "" {
		run("remote", "add", "origin", remote)
	}
}

func TestProjectKeySSHAndHTTPSEqual(t *testing.T) {
	dirSSH := t.TempDir()
	initGitRepo(t, dirSSH, "git@github.com:Acme/demo-api.git")

	dirHTTPS := t.TempDir()
	initGitRepo(t, dirHTTPS, "https://github.com/acme/demo-api")

	dirCreds := t.TempDir()
	initGitRepo(t, dirCreds, "https://user:secret@github.com/Acme/demo-api.git")

	keySSH, err := Key(dirSSH)
	if err != nil {
		t.Fatalf("Key(SSH) failed: %v", err)
	}
	keyHTTPS, err := Key(dirHTTPS)
	if err != nil {
		t.Fatalf("Key(HTTPS) failed: %v", err)
	}
	keyCreds, err := Key(dirCreds)
	if err != nil {
		t.Fatalf("Key(Creds) failed: %v", err)
	}

	want := "github.com/acme/demo-api"
	if keySSH != want {
		t.Fatalf("SSH key = %q, want %q", keySSH, want)
	}
	if keyHTTPS != want {
		t.Fatalf("HTTPS key = %q, want %q", keyHTTPS, want)
	}
	if keyCreds != want {
		t.Fatalf("Creds key = %q, want %q", keyCreds, want)
	}
}

func TestProjectKeySubfolder(t *testing.T) {
	root := t.TempDir()
	initGitRepo(t, root, "git@github.com:Acme/demo-api.git")

	sub := filepath.Join(root, "sub", "dir")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	rootKey, err := Key(root)
	if err != nil {
		t.Fatalf("Key(root): %v", err)
	}
	subKey, err := Key(sub)
	if err != nil {
		t.Fatalf("Key(sub): %v", err)
	}
	if rootKey != subKey {
		t.Fatalf("rootKey %q != subKey %q", rootKey, subKey)
	}
}

func TestProjectKeyNoRemote(t *testing.T) {
	root := t.TempDir()
	initGitRepo(t, root, "")

	sub := filepath.Join(root, "nested")
	if err := os.MkdirAll(sub, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatalf("EvalSymlinks: %v", err)
	}
	want := "path:" + filepath.Clean(realRoot)

	got, err := Key(sub)
	if err != nil {
		t.Fatalf("Key(sub): %v", err)
	}
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}

func TestProjectKeySpacesAndSymlink(t *testing.T) {
	base := t.TempDir()
	realDir := filepath.Join(base, "My Drive", "demo-paper")
	if err := os.MkdirAll(realDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	linkDir := filepath.Join(base, "paper-link")
	if err := os.Symlink(realDir, linkDir); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	realKey, err := Key(realDir)
	if err != nil {
		t.Fatalf("Key(realDir): %v", err)
	}
	linkKey, err := Key(linkDir)
	if err != nil {
		t.Fatalf("Key(linkDir): %v", err)
	}
	if realKey != linkKey {
		t.Fatalf("realKey %q != linkKey %q", realKey, linkKey)
	}
}
