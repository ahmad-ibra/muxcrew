package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Homebrew installs a private app beside the CLI. Its signed bundle identifier
// gives MuxCrew its own notification permission and alert style on macOS.
func notifierBundle() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	path := filepath.Join(filepath.Dir(filepath.Dir(exe)), "libexec", "MuxCrew.app")
	if exists(filepath.Join(path, "Contents", "MacOS", "terminal-notifier")) {
		return path
	}
	return ""
}

// Let a user register the MuxCrew entry in System Settings before any agent finishes.
func testNotification() error {
	app := notifierBundle()
	if app == "" {
		return errors.New("the dedicated notifier is available in the macOS Homebrew package")
	}
	_, err := cmd("/usr/bin/open", "-n", "-g", "-a", app, "--args", "-title", "MuxCrew", "-message", "MuxCrew notification test", "-sound", "default")
	return err
}

// Notification Center invokes the action in a GUI environment. Capture the
// socket, server generation and agent identity while the hook is running.
func (s server) clickableNotification(p Pane, state, sound string) bool {

	exe, err := os.Executable()
	if err != nil {
		return false
	}
	tmux, err := exec.LookPath("tmux")
	if err != nil {
		return false
	}
	pid, err := s.run("display-message", "-p", "#{pid}")
	if err != nil {
		return false
	}
	// Only trusted executable paths and identifiers go into the shell command.
	// Window names and terminal output stay out of it.
	command := "PATH=" + shellQuote(filepath.Dir(tmux)+":/usr/bin:/bin:/usr/sbin:/sbin") + " " + shellQuote(exe) + " focus"
	for _, arg := range []string{string(s), pid, p.ID, strconv.Itoa(p.PID), p.Thread} {
		command += " " + shellQuote(arg)
	}
	args := []string{"-title", "MuxCrew · " + p.Window + " · " + p.Agent, "-message", state, "-sound", sound, "-execute", command}
	if app := notifierBundle(); app != "" {
		_, err = cmd("/usr/bin/open", append([]string{"-n", "-g", "-a", app, "--args"}, args...)...)
		return err == nil
	}
	notifier, err := exec.LookPath("terminal-notifier")
	if err != nil {
		return false
	}
	_, err = cmd(notifier, args...)
	return err == nil
}

type alertClient struct {
	name, session string
	activity      int64
	pid           int
}

func (s server) alertClient(session string) (alertClient, error) {
	raw, err := s.run("list-clients", "-F", "#{client_name}\t#{session_id}\t#{client_activity}\t#{client_pid}\t#{session_name}")
	if err != nil {
		return alertClient{}, err
	}
	var best alertClient
	for _, line := range strings.Split(raw, "\n") {
		f := strings.SplitN(line, "\t", 5)
		if len(f) != 5 || strings.HasPrefix(f[4], interactionPrefix) {
			continue
		}
		when, _ := strconv.ParseInt(f[2], 10, 64)
		pid, _ := strconv.Atoi(f[3])
		c := alertClient{f[0], f[1], when, pid}
		if best.name == "" || (c.session == session && best.session != session) ||
			((c.session == session) == (best.session == session) && c.activity > best.activity) {
			best = c
		}
	}
	if best.name == "" {
		return best, errors.New("No tmux client is attached. Attach to tmux to visit this pane.")
	}
	return best, nil
}

func focusAlert(s server, pid, id, agentPID, thread string) error {
	current, err := s.run("display-message", "-p", "#{pid}")
	if err != nil || current != pid {
		return errors.New("The original tmux server is no longer running.")
	}
	rows, err := s.panes()
	if err != nil {
		return err
	}
	for _, p := range rows {
		if p.ID != id || strconv.Itoa(p.PID) != agentPID || (thread != "" && p.Thread != thread && !(p.Agent == "Codex" && titleMatches(p.Title, thread))) {
			continue
		}
		client, err := s.alertClient(p.SessionID)
		if err != nil {
			return err
		}
		if err = s.jump(client.name, p); err != nil {
			return fmt.Errorf("Could not select the original pane: %w", err)
		}
		if runtime.GOOS == "darwin" {
			activateTerminal(client.pid)
		}
		return nil
	}
	return errors.New("The original agent pane is no longer available.")
}

// Raise the terminal application that owns this client when it runs locally.
// Clients reached over SSH or without a GUI can still switch panes.
func activateTerminal(pid int) {
	for range 32 {
		if pid <= 1 {
			return
		}
		raw, err := cmd("ps", "-o", "ppid=,comm=", "-p", strconv.Itoa(pid))
		if err != nil {
			return
		}
		parts := strings.Fields(raw)
		if len(parts) < 2 {
			return
		}
		path := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(raw), parts[0]))
		if app, _, ok := strings.Cut(path, ".app/Contents/"); ok && filepath.IsAbs(app) {
			_, _ = cmd("open", "-a", app+".app")
			return
		}
		pid, _ = strconv.Atoi(parts[0])
	}
}
