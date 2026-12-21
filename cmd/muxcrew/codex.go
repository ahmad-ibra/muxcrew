package main

import (
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Codex renders the full UUID or the first 29 characters followed by "...".
var threadUUID = regexp.MustCompile("(?i)^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")

func titleMatches(title, id string) bool {
	if !threadUUID.MatchString(id) {
		return false
	}
	for field := range strings.FieldsSeq(title) {
		if strings.EqualFold(field, id) || strings.EqualFold(field, id[:29]+"...") {
			return true
		}
	}
	return false
}

func socketRegistry() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(cache, "muxcrew", "servers"), nil
}

// Plugin load registers nonstandard -S sockets too. The registry holds socket
// paths only. A restarted server is discovered at the same path.
func registerServer() error {
	socket, err := tm("display-message", "-p", "#{socket_path}")
	if err != nil {
		return err
	}
	dir, err := socketRegistry()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, base64.RawURLEncoding.EncodeToString([]byte(socket))), nil, 0600)
}

func locateThread(id string) (string, string, error) {
	dir, err := socketRegistry()
	if err != nil {
		return "", "", err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", "", err
	}
	inherited, _, _ := strings.Cut(os.Getenv("TMUX"), ",")
	sockets := []string{inherited}
	// A daemon launched outside tmux may not inherit TMUX at all.
	if path, err := tm("-L", "default", "display-message", "-p", "#{socket_path}"); err == nil {
		sockets = append(sockets, path)
	}
	for _, e := range entries {
		if path, err := base64.RawURLEncoding.DecodeString(e.Name()); err == nil {
			sockets = append(sockets, string(path))
		}
	}
	seen := map[string]bool{}
	var target, pane string
	for _, path := range sockets {
		if path == "" {
			continue
		}
		path, err = filepath.EvalSymlinks(path)
		if err != nil || seen[path] {
			continue
		}
		seen[path] = true
		rows, err := server(path).panes()
		if err != nil {
			continue
		}
		for _, p := range rows {
			if p.Agent != "Codex" || !titleMatches(p.Title, id) {
				continue
			}
			if pane != "" {
				return "", "", nil
			}
			target, pane = path, p.ID
		}
	}
	return target, pane, nil
}
