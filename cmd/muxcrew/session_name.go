package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func renameSelection(target Pane, name string) string {
	// Re-read the selected pane, which can move, exit, or switch threads while editing.
	rows, err := inventory()
	if err != nil {
		return err.Error()
	}
	for _, p := range rows {
		if p.ID != target.ID || p.WindowID != target.WindowID || p.Agent != target.Agent || p.PID != target.PID || p.Thread != target.Thread {
			continue
		}
		// tmux evaluates formats in rename-window even for literal argv.
		if _, err = tm("rename-window", "-t", p.WindowID, "--", strings.ReplaceAll(name, "#", "##")); err != nil {
			return "Could not rename window: " + err.Error()
		}
		switch {
		case !threadUUID.MatchString(p.Thread):
			err = errors.New("waiting for a session hook")
		case p.Agent == "Codex":
			err = renameCodex(p, name)
		default:
			err = renameClaude(p, name)
		}
		if err != nil {
			return "Window renamed; " + p.Agent + " session rename failed: " + clean(err.Error())
		}
		return "Renamed window and " + p.Agent + " session to " + name
	}
	return "Selected agent changed; reopen rename"
}

func claudeProjects(dir string) string {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(home, ".claude")
	}
	return filepath.Join(dir, "projects")
}

func claudeProject(store, transcript, id string) string {
	if !threadUUID.MatchString(id) || filepath.Base(transcript) != id+".jsonl" {
		return ""
	}
	dir := filepath.Dir(transcript)
	projects := claudeProjects(store)
	if filepath.Dir(dir) != projects {
		// macOS may report /private/var where the profile uses /var, or
		// the user may symlink their configuration directory.
		fromHook, err := os.Stat(filepath.Dir(dir))
		expected, profileErr := os.Stat(projects)
		if err != nil || profileErr != nil || !os.SameFile(fromHook, expected) {
			return ""
		}
	}
	return filepath.Base(dir)
}

func renameClaude(p Pane, name string) error {
	if p.Project == "" || !filepath.IsLocal(p.Project) || filepath.Base(p.Project) != p.Project || p.Project == "." {
		return errors.New("waiting for a local session transcript")
	}
	root, err := os.OpenRoot(claudeProjects(p.StoreDir))
	if err != nil {
		return err
	}
	defer root.Close()
	// Match the Agent SDK's rename_session: append one custom-title entry to
	// the existing session. The live CLI picks it up on its next metadata write.
	f, err := root.OpenFile(filepath.Join(p.Project, p.Thread+".jsonl"), os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("expected a regular transcript file")
	}
	return json.NewEncoder(f).Encode(map[string]string{"type": "custom-title", "customTitle": name, "sessionId": p.Thread})
}

// Prefer the live daemon so the active TUI receives thread/name/updated.
// A standalone local app server can rename persisted threads without a daemon.
func renameCodex(p Pane, name string) error {
	if err := codexNameRPC(p, name, "proxy"); err == nil {
		return nil
	}
	return codexNameRPC(p, name)
}

func codexNameRPC(p Pane, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, "codex", append([]string{"app-server"}, args...)...)
	if p.StoreDir != "" {
		c.Env = append(os.Environ(), "CODEX_HOME="+p.StoreDir)
	}
	in, err := c.StdinPipe()
	if err != nil {
		return err
	}
	out, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	defer func() {
		in.Close()
		cancel()
		c.Wait()
	}()
	writer := json.NewEncoder(in)
	lines := bufio.NewScanner(out)
	lines.Buffer(make([]byte, 4096), 8<<20)
	request := func(id int, method string, params any) error {
		if err := writer.Encode(map[string]any{"id": id, "method": method, "params": params}); err != nil {
			return err
		}
		for lines.Scan() {
			var response struct {
				ID     int
				Error  *struct{ Message string }
				Result json.RawMessage
			}
			if err := json.Unmarshal(lines.Bytes(), &response); err != nil {
				return err
			}
			if response.ID != id {
				continue
			}
			if response.Error != nil {
				return errors.New(response.Error.Message)
			}
			if response.Result == nil {
				return fmt.Errorf("missing response to %s", method)
			}
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := lines.Err(); err != nil {
			return err
		}
		return fmt.Errorf("Codex closed before replying to %s", method)
	}
	if err := request(1, "initialize", map[string]any{"clientInfo": map[string]string{"name": "muxcrew", "version": "1"}}); err != nil {
		return err
	}
	if err := writer.Encode(map[string]string{"method": "initialized"}); err != nil {
		return err
	}
	return request(2, "thread/name/set", map[string]string{"threadId": p.Thread, "name": name})
}
