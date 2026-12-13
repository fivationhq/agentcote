package projectkey

import (
	"bytes"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
)

// Key resolves a stable project key for cwd:
//   - Resolves symlinks with filepath.EvalSymlinks.
//   - If inside a git repo with an origin remote, returns NormalizeRemote(origin).
//   - If inside a git repo without an origin remote, returns "path:" + toplevel.
//   - If not inside a git repo, returns "path:" + cleaned resolved cwd.
func Key(cwd string) (string, error) {
	resolved, err := resolvePath(cwd)
	if err != nil {
		return "", err
	}

	top, ok := gitTopLevel(resolved)
	if !ok {
		return "path:" + resolved, nil
	}
	if realTop, err := resolvePath(top); err == nil {
		top = realTop
	}

	if origin := gitOrigin(top); origin != "" {
		if norm := NormalizeRemote(origin); norm != "" {
			return norm, nil
		}
	}
	return "path:" + top, nil
}

// Remote returns the normalized origin remote for cwd, or "" if unavailable.
func Remote(cwd string) string {
	resolved, err := resolvePath(cwd)
	if err != nil {
		return ""
	}
	top, ok := gitTopLevel(resolved)
	if !ok {
		return ""
	}
	return NormalizeRemote(gitOrigin(top))
}

// NormalizeRemote normalizes SSH and HTTPS git remote URLs to lowercase
// "host/owner/repo" without credentials or a trailing ".git".
func NormalizeRemote(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}

	var host, repoPath string

	if strings.Contains(s, "://") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return ""
		}
		host = u.Hostname()
		repoPath = u.Path
	} else if colon := strings.IndexByte(s, ':'); colon > 0 {
		// SCP-like syntax: [user@]host:owner/repo.git
		hostPart := s[:colon]
		if at := strings.LastIndexByte(hostPart, '@'); at >= 0 {
			hostPart = hostPart[at+1:]
		}
		host = hostPart
		repoPath = s[colon+1:]
	} else {
		return ""
	}

	host = strings.ToLower(strings.TrimSpace(host))
	repoPath = strings.Trim(repoPath, "/")
	if len(repoPath) >= 4 && strings.EqualFold(repoPath[len(repoPath)-4:], ".git") {
		repoPath = repoPath[:len(repoPath)-4]
	}
	repoPath = strings.ToLower(strings.Trim(repoPath, "/"))
	if host == "" || repoPath == "" {
		return ""
	}
	return host + "/" + repoPath
}

func resolvePath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	realPath, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return filepath.Clean(abs), nil
	}
	return filepath.Clean(realPath), nil
}

func gitTopLevel(dir string) (string, bool) {
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", false
	}
	top := strings.TrimSpace(out.String())
	if top == "" {
		return "", false
	}
	return top, true
}

func gitOrigin(dir string) string {
	cmd := exec.Command("git", "-C", dir, "remote", "get-url", "origin")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return ""
	}
	return strings.TrimSpace(out.String())
}
