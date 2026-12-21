package main

import (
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

func locateThread(id string) (string, string) {
	inherited, _, _ := strings.Cut(os.Getenv("TMUX"), ",")
	sockets := []string{inherited}
	// A daemon launched outside tmux may not inherit TMUX at all.
	if path, err := tm("-L", "default", "display-message", "-p", "#{socket_path}"); err == nil {
		sockets = append(sockets, path)
	}
	seen := map[string]bool{}
	var target, pane string
	for _, path := range sockets {
		if path == "" {
			continue
		}
		path, err := filepath.EvalSymlinks(path)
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
				return "", ""
			}
			target, pane = path, p.ID
		}
	}
	return target, pane
}
