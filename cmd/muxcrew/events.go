package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
)

type event struct {
	Transcript  string          `json:"transcript_path"`
	LastMessage string          `json:"last_assistant_message"`
	Result      json.RawMessage `json:"tool_response"`
	Input       json.RawMessage `json:"tool_input"`
	Message     string          `json:"message"`
	Reason      string          `json:"reason"`
	ToolID      string          `json:"tool_use_id"`
	RequestID   string          `json:"request_id"`
	SessionID   string          `json:"session_id"`
	Kind        string          `json:"hook_event_name"`
	Tool        string          `json:"tool_name"`
	Type        string          `json:"notification_type"`
	AgentID     string          `json:"agent_id"`
}

func (e event) state() string {
	if e.AgentID != "" {
		return ""
	}
	switch e.Kind {
	case "SessionStart", "Interrupt", "StopFailure":
		return "Idle"
	case "UserPromptSubmit", "PostToolUse":
		return "Working"
	case "PreToolUse":
		switch strings.ToLower(e.Tool) {
		case "askuserquestion", "exitplanmode", "request_user_input":
			return "Needs input"
		}
		return "Working"
	case "PermissionRequest", "Elicitation":
		return "Needs input"
	case "Notification":
		switch e.Type {
		case "permission_prompt", "agent_needs_input", "elicitation_dialog", "elicitation_url_dialog":
			return "Needs input"
		}
	case "Stop":
		return "Ready"
	case "SessionEnd":
		return "Awaiting hook"
	}
	return ""
}
func record(agent string, r io.Reader) error {
	id := os.Getenv("TMUX_PANE")
	if agent != "codex" && (id == "" || os.Getenv("TMUX") == "") {
		return nil
	}
	var e event
	if err := json.NewDecoder(io.LimitReader(r, 16<<20)).Decode(&e); err != nil {
		return err
	}
	state := e.state()
	if state == "" {
		return nil
	}
	socket, _, _ := strings.Cut(os.Getenv("TMUX"), ",")
	thread := ""
	if agent == "codex" && e.SessionID != "" && !threadUUID.MatchString(e.SessionID) {
		return nil
	}
	if threadUUID.MatchString(e.SessionID) {
		thread = strings.ToLower(e.SessionID)
		if agent == "codex" {
			socket, id = locateThread(thread)
		}
	}
	if socket == "" || id == "" {
		return nil
	}
	srv := server(socket)
	var notice *Pane
	redraw := false
	err := srv.locked(func(rows []Pane) error {
		for _, p := range rows {
			if p.ID != id || !strings.EqualFold(p.Agent, agent) || agent == "codex" && thread != "" && !titleMatches(p.Title, thread) || agent == "claude" && !emittedBy(p.PID) {
				continue
			}
			next, alert := p.attention.transition(e, thread, time.Now().UnixNano())
			next.StoreDir = os.Getenv("CODEX_HOME")
			if agent == "claude" {
				next.StoreDir = os.Getenv("CLAUDE_CONFIG_DIR")
				next.Project = claudeProject(next.StoreDir, e.Transcript, thread)
			}
			if next.State == "Ready" && !next.Seen {
				visible, _ := srv.clients("#{pane_id}")
				// A pane can stay focused while its owner is away. Only a subsequent
				// visit, an explicit dismissal, or the next turn consumes this reply.
				if len(visible) > 0 {
					next.Focused = slices.Contains(visible, id)
				}
			}
			if err := srv.save(id, next); err != nil {
				return err
			}
			redraw = next.State != p.State || next.Seen != p.Seen || next.Until != p.Until
			if alert {
				p.attention = next
				notice = &p
			}
			break
		}
		return nil
	})
	if redraw {
		srv.refresh()
	}
	if err == nil && notice != nil {
		srv.notify(*notice, state)
	}
	return err
}

func (srv server) notify(p Pane, state string) {
	title := p.Window + " · " + p.Agent
	clients, _ := srv.clients("#{client_name}")
	for _, c := range clients {
		_, _ = srv.run("display-message", "-c", c, "-l", title+" · "+state)
	}
	if runtime.GOOS == "darwin" {
		sound := "default"
		if state == "Ready" {
			sound = "Pop"
		}
		if srv.clickableNotification(p, state, sound) || notifierBundle() != "" {
			return
		}
		// Pass titles as argv so user window names never become AppleScript source.
		_, _ = cmd("osascript", "-e", "on run argv", "-e", "display notification (item 2 of argv) with title (item 1 of argv) sound name (item 3 of argv)", "-e", "end run", "--", title, state, sound)
	}
}

type hookGroup struct {
	Hooks []map[string]string `json:"hooks"`
}

var hookEvents = map[string][]string{
	"claude": {"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "Notification", "PostToolUse", "Stop", "StopFailure", "SessionEnd"},
	"codex":  {"SessionStart", "UserPromptSubmit", "PreToolUse", "PermissionRequest", "PostToolUse", "Stop", "Interrupt"},
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
func configureHooks(install bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	for _, agent := range []string{"claude", "codex"} {
		dir := filepath.Join(home, "."+agent)
		file := "settings.json"
		env := "CLAUDE_CONFIG_DIR"
		if agent == "codex" {
			file = "hooks.json"
			env = "CODEX_HOME"
		}
		if custom := os.Getenv(env); custom != "" {
			dir = custom
		}
		path := filepath.Join(dir, file)
		if agent == "codex" && (install || exists(dir)) {
			if err := os.MkdirAll(dir, 0700); err != nil {
				return err
			}
			if err := editTitle(filepath.Join(dir, "config.toml"), install); err != nil {
				return fmt.Errorf("Codex terminal title: %w", err)
			}
		}
		if !install {
			if _, err := os.Stat(path); os.IsNotExist(err) {
				continue
			}
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		if err := editHooks(path, agent, install); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		fmt.Println(path)
	}
	return nil
}
func editHooks(path, agent string, install bool) error {
	// Keep symlink-managed dotfiles linked to their original destination.
	info, _ := os.Lstat(path)
	link := info != nil && info.Mode()&os.ModeSymlink != 0
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	} else if !os.IsNotExist(err) {
		return err
	} else if info, _ := os.Lstat(path); info != nil {
		return fmt.Errorf("refusing to replace dangling symlink")
	}
	dir := filepath.Dir(path)
	lock, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	doc := map[string]json.RawMessage{}
	perm := os.FileMode(0600)
	old, err := os.ReadFile(path)
	if err == nil {
		if err = json.Unmarshal(old, &doc); err != nil {
			return err
		}
		info, err := os.Stat(path)
		if err != nil {
			return err
		}
		perm = info.Mode().Perm()
	} else if !os.IsNotExist(err) {
		return err
	}
	if doc == nil {
		return fmt.Errorf("expected JSON object")
	}
	groups := map[string][]json.RawMessage{}
	if raw := doc["hooks"]; raw != nil {
		if err = json.Unmarshal(raw, &groups); err != nil {
			return err
		}
		if groups == nil {
			return fmt.Errorf("expected hooks object")
		}
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	const marker = " # muxcrew-managed"
	command := shellQuote(exe) + " event " + agent + marker
	changed := false
	for _, kind := range hookEvents[agent] {
		previous := groups[kind]
		remaining := []json.RawMessage{}
		for _, raw := range previous {
			var g struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			}
			if json.Unmarshal(raw, &g) == nil && len(g.Hooks) == 1 && strings.HasSuffix(g.Hooks[0].Command, marker) {
				continue
			}
			remaining = append(remaining, raw)
		}
		if install {
			entry, _ := json.Marshal(hookGroup{[]map[string]string{{"type": "command", "command": command}}})
			remaining = append(remaining, entry)
		}
		before, _ := json.Marshal(previous)
		after, _ := json.Marshal(remaining)
		if len(previous) == 0 && len(remaining) == 0 || string(before) == string(after) {
			continue
		}
		changed = true
		if len(remaining) == 0 {
			delete(groups, kind)
		} else {
			groups[kind] = remaining
		}
	}
	if !changed {
		return nil
	}
	if len(groups) == 0 {
		delete(doc, "hooks")
	} else {
		doc["hooks"], _ = json.Marshal(groups)
	}
	// Removal leaves no empty file behind where install created one.
	if !install && len(doc) == 0 && !link {
		return os.Remove(path)
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	return atomicWrite(path, append(data, '\n'), perm)
}

func atomicWrite(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".muxcrew-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(perm); err == nil {
		_, err = f.Write(data)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
