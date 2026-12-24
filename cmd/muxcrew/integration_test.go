package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "resume-here" {
		if resumeHere() != nil {
			os.Exit(1)
		}
		return
	}
	if a := filepath.Base(os.Args[0]); a == "codex" || a == "claude" {
		if output := os.Getenv("MUXCREW_TEST_RESUMES"); output != "" && len(os.Args) > 1 {
			dir, _ := os.Getwd()
			profile := os.Getenv("CODEX_HOME")
			if a == "claude" {
				profile = os.Getenv("CLAUDE_CONFIG_DIR")
			}
			_ = os.WriteFile(filepath.Join(output, os.Getenv("TMUX_PANE")), []byte(strings.Join(append([]string{a, dir, profile}, os.Args[1:]...), "\n")), 0600)
		}
		if a == "codex" {
			if len(os.Args) > 1 && os.Args[1] == "app-server" {
				for !exists(os.Getenv("MUXCREW_TEST_RENAME_READY")) {
					time.Sleep(20 * time.Millisecond)
				}
				fmt.Println(`{"id":1,"result":{}}`)
				// Read the requests before closing, so the client can finish writing.
				reader := bufio.NewReader(os.Stdin)
				for range 3 {
					if _, err := reader.ReadString('\n'); err != nil {
						return
					}
				}
				fmt.Println(`{"id":2,"result":{}}`)
				return
			}
			fmt.Println("\x1b[35mUpdated README and ran the test suite.\x1b[0m")
			if log := os.Getenv("MUXCREW_TEST_DRAFTS"); log != "" {
				scanner := bufio.NewScanner(os.Stdin)
				for scanner.Scan() {
					_ = os.WriteFile(filepath.Join(log, os.Getenv("TMUX_PANE")), scanner.Bytes(), 0600)
				}
			} else {
				time.Sleep(4 * time.Minute)
			}
			return
		}
		fmt.Println("Would you like to run the integration tests?")
		// Claude runs hooks as its own children, so the stand-in delivers queued payloads itself.
		for end := time.Now().Add(4 * time.Minute); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
			queued, _ := filepath.Glob(filepath.Join(os.Getenv("MUXCREW_TEST_HOOKS"), "*.json"))
			for _, path := range queued {
				payload, err := os.Open(path)
				if err != nil {
					continue
				}
				c := exec.Command("muxcrew", "event", "claude")
				c.Stdin = payload
				if out, err := c.CombinedOutput(); err != nil {
					_ = os.WriteFile(path+".err", fmt.Appendf(out, " %v", err), 0600)
				}
				payload.Close()
				os.Remove(path)
			}
		}
		return
	}
	os.Exit(m.Run())
}
func TestLiveTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("requires tmux")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	// Short socket name also fits macOS sockaddr_un under long TMPDIR paths.
	sockDir, err := os.MkdirTemp("/tmp", "muxcrew-test-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	// A hook without TMUX probes the default socket, so keep that one isolated.
	t.Setenv("TMUX_TMPDIR", sockDir)
	socket := filepath.Join(sockDir, fmt.Sprintf("tmux-%d", os.Getuid()), "default")
	if err = os.Mkdir(filepath.Dir(socket), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMUX", socket+",0,0")
	t.Setenv("TMUX_PANE", "")
	tool := filepath.Join(bin, "muxcrew")
	if out, err := exec.Command("go", "build", "-o", tool, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	renameReady := filepath.Join(dir, "rename-ready")
	t.Setenv("MUXCREW_TEST_RENAME_READY", renameReady)
	logFile := filepath.Join(dir, "notifications")
	t.Setenv("MUXCREW_TEST_ALERT_LOG", logFile)
	// Panes inherit the environment the server starts with, hooks included.
	clickFile := filepath.Join(dir, "click action")
	t.Setenv("MUXCREW_CLICK_LOG", clickFile)
	claudeDir := filepath.Join(dir, "claude-profile")
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	hooks := filepath.Join(dir, "hooks")
	strayHooks := filepath.Join(dir, "stray-hooks")
	for _, queue := range []string{hooks, strayHooks} {
		if err := os.Mkdir(queue, 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MUXCREW_TEST_HOOKS", hooks)
	t.Setenv("MUXCREW_TEST_DRAFTS", dir)
	if err := os.WriteFile(filepath.Join(bin, "osascript"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" >> \"$MUXCREW_TEST_ALERT_LOG\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	notifier := filepath.Join(bin, "terminal-notifier")
	// Exercise Script Editor fallback for the first events, even on hosts
	// where the actual notifier is installed.
	if err := os.WriteFile(notifier, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	// Use two inert foreground processes to exercise real tmux and ps discovery.
	sleep, _ := os.Executable()
	data, err := os.ReadFile(sleep)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range []string{"codex", "claude"} {
		if err = os.WriteFile(filepath.Join(bin, a), data, 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(name string, args ...string) string {
		t.Helper()
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("tmux", "-S", socket, "-f", "/dev/null", "new-session", "-d", "-s", "dev", "-n", "one", filepath.Join(bin, "codex"), "240")
	defer exec.Command("tmux", "-S", socket, "kill-server").Run()
	run("tmux", "new-window", "-d", "-n", "two", filepath.Join(bin, "claude"), "240")
	id := run("tmux", "display-message", "-p", "-t", "dev:one", "#{pane_id}")
	t.Setenv("TMUX_PANE", id)

	// Upgrade an existing segment in place without moving the user's clock.
	run("tmux", "set", "-g", "status-right", "before #("+shellQuote(tool)+" status)after")
	run("tmux", "set", "-g", "status-right-length", "70")
	for range 2 {
		run("sh", filepath.Join("..", "..", "muxcrew.tmux"))
	}
	if got := run("tmux", "show", "-gv", "status-right"); got != "before #("+shellQuote(tool)+" status --bar)after" {
		t.Fatalf("status segment upgrade: %s", got)
	}
	if got := run("tmux", "show", "-gv", "status-right-length"); got != "70" {
		t.Fatalf("status budget after upgrade = %s", got)
	}
	// A budget the plugin reserved for the old label grows to fit the bar once.
	run("tmux", "set", "-g", "status-right", "before #("+shellQuote(tool)+" status)after")
	run("tmux", "set", "-g", "@muxcrew-status-length", "70")
	for range 2 {
		run("sh", filepath.Join("..", "..", "muxcrew.tmux"))
	}
	if got := run("tmux", "show", "-gv", "status-right-length"); got != "76" {
		t.Fatalf("plugin budget after upgrade = %s", got)
	}
	// A config reload resets the user's options and the plugin reserves the bar again.
	for _, reload := range []struct{ length, want string }{{"50", "86"}, {"86", "86"}} {
		run("tmux", "set", "-g", "status-right", "%H:%M")
		run("tmux", "set", "-g", "status-right-length", reload.length)
		for range 2 {
			run("sh", filepath.Join("..", "..", "muxcrew.tmux"))
		}
		if got := run("tmux", "show", "-gv", "status-right-length"); got != reload.want {
			t.Fatalf("status budget after reload at %s = %s", reload.length, got)
		}
	}
	if keys := run("tmux", "list-keys", "-T", "prefix", "g"); !strings.Contains(keys, "display-popup") {
		t.Fatal(keys)
	}
	event := func(kind string) error {
		c := exec.Command(tool, "event", "codex")
		c.Stdin = strings.NewReader(fmt.Sprintf(`{"hook_event_name":%q}`, kind))
		if out, err := c.CombinedOutput(); err != nil {
			return fmt.Errorf("%w %s", err, out)
		}
		return nil
	}
	wait := func(check func() bool) {
		t.Helper()
		for i := 0; i < 70; i++ {
			if check() {
				return
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("timed out waiting for agent state")
	}
	wait(func() bool {
		v := run(tool, "list")
		return strings.Contains(v, "one\tCodex") && strings.Contains(v, "two\tClaude")
	})
	// One prompt reaches the agent's hooks as several simultaneous events.
	var wg sync.WaitGroup
	failed := make(chan error, 8)
	for i := 0; i < cap(failed); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			failed <- event("PermissionRequest")
		}()
	}
	wg.Wait()
	close(failed)
	for err := range failed {
		if err != nil {
			t.Fatal(err)
		}
	}
	if v := run(tool, "list"); !strings.Contains(v, "one\tCodex\tNeeds input") {
		t.Fatal(v)
	}
	run("tmux", "rename-window", "-t", id, "release review")
	for i := 0; i < 2; i++ {
		if err := event("Stop"); err != nil {
			t.Fatal(err)
		}
	}
	if runtime.GOOS == "darwin" {
		notices, err := os.ReadFile(logFile)
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range []string{"one · Codex", "Needs input", "release review · Codex", "Ready"} {
			if strings.Count(string(notices), msg) != 1 {
				t.Fatalf("missing or duplicate %q: %s", msg, notices)
			}
		}
		if !strings.Contains(string(notices), "default\n") || !strings.Contains(string(notices), "Pop\n") {
			t.Fatalf("sound arguments: %s", notices)
		}
	}
	if v := run(tool, "list"); !strings.Contains(v, "release review\tCodex\tReady") {
		t.Fatal(v)
	}
	// The server runs hooks with the wrong (or absent) tmux environment.
	// Two foreground Codex clients have distinct thread IDs even in the same cwd.
	const thread = "01936234-5678-7abc-8123-0123456789ab"
	const other = "01936234-5678-7abc-8123-fedcba987654"
	second := run("tmux", "new-window", "-d", "-P", "-F", "#{pane_id}", "-n", "second codex", filepath.Join(bin, "codex"), "240")
	run("tmux", "select-pane", "-t", id, "-T", other[:29]+"... | repo")
	run("tmux", "select-pane", "-t", second, "-T", thread[:29]+"... | repo")
	daemonEvent := func(kind string, withEnv bool) {
		t.Helper()
		c := exec.Command(tool, "event", "codex")
		c.Env = os.Environ()
		if !withEnv {
			c.Env = append(c.Env, "TMUX=", "TMUX_PANE=")
		}
		c.Stdin = strings.NewReader(fmt.Sprintf(`{"session_id":%q,"hook_event_name":%q}`, thread, kind))
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("daemon hook: %s %v", out, err)
		}
	}
	original := run("tmux", "show-options", "-pqv", "-t", id, "@muxcrew_hook")
	daemonEvent("PermissionRequest", true)
	if !strings.Contains(run(tool, "list"), "second codex\tCodex\tNeeds input") || run("tmux", "show-options", "-pqv", "-t", id, "@muxcrew_hook") != original {
		t.Fatal("wrong pane for daemon event")
	}
	daemonEvent("Stop", false)
	if !strings.Contains(run(tool, "list"), "second codex\tCodex\tReady") {
		t.Fatal("daemon outside tmux did not reach default server")
	}
	run("tmux", "select-pane", "-t", id, "-T", thread[:29]+"... | repo")
	daemonEvent("UserPromptSubmit", true)
	if !strings.Contains(run(tool, "list"), "second codex\tCodex\tReady") || run("tmux", "show-options", "-pqv", "-t", id, "@muxcrew_hook") != original {
		t.Fatal("ambiguous event was delivered")
	}
	run("tmux", "select-pane", "-t", second, "-T", other[:29]+"... | repo")
	if !strings.Contains(run(tool, "list"), "second codex\tCodex\tAwaiting hook") {
		t.Fatal("old conversation status carried over")
	}
	run("tmux", "kill-pane", "-t", second)
	run("tmux", "select-pane", "-t", id, "-T", thread)
	daemonEvent("SessionStart", true)
	// Launch the actual dashboard on a pty and inspect its visible output.
	picker := run("tmux", "new-window", "-d", "-P", "-F", "#{pane_id}", "-n", "picker", shellQuote(tool)+" view")
	wait(func() bool {
		return strings.Contains(run("tmux", "capture-pane", "-p", "-t", picker), "release review")
	})
	// Hold a real picker rename inside the stand-in Codex RPC until the wheel advances.
	run("tmux", "send-keys", "-t", picker, "R", "Enter")
	frame := func() string {
		screen := run("tmux", "capture-pane", "-p", "-t", picker)
		for _, line := range strings.Split(screen, "\n") {
			if before, _, ok := strings.Cut(line, " Renaming to release review"); ok {
				return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(before), "MuxCrew"))
			}
		}
		return ""
	}
	var first string
	wait(func() bool { first = frame(); return first != "" })
	run("tmux", "send-keys", "-t", picker, "Enter", "q")
	wait(func() bool { next := frame(); return next != "" && next != first })
	if err := os.WriteFile(renameReady, nil, 0600); err != nil {
		t.Fatal(err)
	}
	wait(func() bool {
		return strings.Contains(run("tmux", "capture-pane", "-p", "-t", picker), "Renamed window and Codex session to release review")
	})
	// Compare the actual colored terminal output in both live and scrollback views.
	for _, scrollback := range []bool{false, true} {
		if scrollback {
			run("tmux", "send-keys", "-t", picker, "Tab")
		}
		wait(func() bool {
			capture := run("tmux", "capture-pane", "-pe", "-t", picker)
			if strings.Contains(capture, "(scrollback)") != scrollback {
				return false
			}
			for _, line := range previewRows(capture) {
				for _, run := range line.runs {
					fg, _, _ := run.style.Decompose()
					if strings.Contains(run.text, "Updated README") && fg == tcell.PaletteColor(5) {
						return true
					}
				}
			}
			return false
		})
	}
	// Interact straight from the scrollback snapshot.
	run("tmux", "send-keys", "-t", picker, "r")
	wait(func() bool {
		return strings.Contains(run("tmux", "capture-pane", "-p", "-t", picker), "F12  Back to picker")
	})
	// Root-table bindings keep working inside the interactive popup.
	run("tmux", "bind-key", "-n", "F5", "set-option", "-g", "@muxcrew_test_root", "seen")
	run("tmux", "send-keys", "-t", picker, "F5")
	wait(func() bool {
		return run("tmux", "show-options", "-gqv", "@muxcrew_test_root") == "seen"
	})
	run("tmux", "send-keys", "-t", picker, "-l", "sample input")
	wait(func() bool {
		return strings.Contains(run("tmux", "capture-pane", "-p", "-t", id), "sample input")
	})
	run("tmux", "send-keys", "-t", picker, "F12")
	// Returning shows the live pane rather than the earlier snapshot.
	wait(func() bool {
		capture := run("tmux", "capture-pane", "-p", "-t", picker)
		return strings.Contains(capture, "Pane preview") && !strings.Contains(capture, "(scrollback)")
	})
	run("tmux", "send-keys", "-t", picker, "r")
	// The session exists before the popup client attaches; keys sent earlier reach the picker.
	wait(func() bool {
		return strings.Contains(run("tmux", "capture-pane", "-p", "-t", picker), "F12  Back to picker")
	})
	run("tmux", "send-keys", "-t", picker, "C-b", "d")
	wait(func() bool {
		return !strings.Contains(run("tmux", "list-sessions", "-F", "#{session_name}"), interactionPrefix)
	})
	if run("tmux", "display-message", "-p", "-t", id, "#{pane_dead}") != "0" {
		t.Fatal("original agent exited")
	}
	// Closing the picker's terminal mid-interaction must not strand the grouped session.
	run("tmux", "send-keys", "-t", picker, "r")
	wait(func() bool {
		return strings.Contains(run("tmux", "list-sessions", "-F", "#{session_name}"), interactionPrefix)
	})
	run("tmux", "kill-pane", "-t", picker)
	wait(func() bool {
		return !strings.Contains(run("tmux", "list-sessions", "-F", "#{session_name}"), interactionPrefix)
	})
	if run("tmux", "display-message", "-p", "-t", id, "#{pane_dead}") != "0" {
		t.Fatal("original agent exited")
	}
	// Use an actual attached client to exercise the prefix binding and ordinary
	// tmux window visits without borrowing the developer's tmux socket.
	lobby := run("tmux", "new-window", "-d", "-P", "-F", "#{pane_id}", "-n", "lobby", "sleep 240")
	run("tmux", "select-window", "-t", lobby)
	driver := run("tmux", "new-session", "-d", "-P", "-F", "#{pane_id}", "-s", "driver", "env -u TMUX tmux -S "+shellQuote(socket)+" attach-session -t dev")
	wait(func() bool { return run("tmux", "list-clients", "-F", "#{session_name}") == "dev" })
	two := run("tmux", "display-message", "-p", "-t", "dev:two", "#{pane_id}")
	// Use the real prefix binding. "release review" sorts before "two",
	// but opening the picker from "two" should show its preview first.
	run("tmux", "select-window", "-t", two)
	run("tmux", "send-keys", "-t", driver, "C-b", "g")
	attachedView := func() string { return run("tmux", "capture-pane", "-p", "-t", driver) }
	wait(func() bool { return strings.Contains(attachedView(), "Pane preview · two") })
	run("tmux", "send-keys", "-t", driver, "k")
	wait(func() bool { return strings.Contains(attachedView(), "Pane preview · release review") })
	run("tmux", "send-keys", "-t", driver, "q")
	wait(func() bool { return !strings.Contains(attachedView(), "Pane preview") })
	run("tmux", "select-window", "-t", lobby)
	externalEvent := func(agent, pane, payload string) {
		t.Helper()
		c := exec.Command(tool, "event", agent)
		c.Env = append(os.Environ(), "TMUX_PANE="+pane)
		c.Stdin = strings.NewReader(payload)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("event: %s %v", out, err)
		}
	}
	externalEvent("codex", id, `{"hook_event_name":"PermissionRequest","tool_input":{"description":"Run integration tests?"},"tool_use_id":"r1"}`)
	sent := 0
	claudeEvent := func(queue, payload string) {
		t.Helper()
		sent++
		path := filepath.Join(queue, fmt.Sprintf("%d.json", sent))
		if err := os.WriteFile(path+".tmp", []byte(payload), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".tmp", path); err != nil {
			t.Fatal(err)
		}
		wait(func() bool { return !exists(path) })
		if out, err := os.ReadFile(path + ".err"); err == nil {
			t.Fatalf("event: %s", out)
		}
	}
	const claudeID = "210ec630-5ea5-48b4-bd1c-cdd178a941e7"
	const strayID = "7b0d0e52-93c4-4f0a-9d0e-2f3c1a5b6d7e"
	project := filepath.Join(claudeDir, "projects", "-workspace")
	if err := os.MkdirAll(project, 0700); err != nil {
		t.Fatal(err)
	}
	transcript := filepath.Join(project, claudeID+".jsonl")
	strayTranscript := filepath.Join(project, strayID+".jsonl")
	for _, path := range []string{transcript, strayTranscript} {
		if err := os.WriteFile(path, []byte("{}\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	claudeEvent(hooks, fmt.Sprintf(`{"hook_event_name":"PermissionRequest","message":"Approve release?","session_id":%q,"transcript_path":%q}`, claudeID, transcript))
	// Another Claude that inherited the pane's environment is a different conversation.
	stray := exec.Command(filepath.Join(bin, "claude"))
	stray.Env = append(os.Environ(), "TMUX_PANE="+two, "MUXCREW_TEST_HOOKS="+strayHooks)
	if err := stray.Start(); err != nil {
		t.Fatal(err)
	}
	defer stray.Wait()
	defer stray.Process.Kill()
	claudeEvent(strayHooks, fmt.Sprintf(`{"hook_event_name":"Stop","session_id":%q,"transcript_path":%q}`, strayID, strayTranscript))
	if got := run(tool, "status"); got != "2 need input" {
		t.Fatal(got)
	}
	if got := run(tool, "status", "--bar"); got != "Inbox 2 (2 input) · 0 working" {
		t.Fatal(got)
	}
	current := func() string { return run("tmux", "list-clients", "-F", "#{pane_id}") }
	for _, want := range []string{id, two, id} {
		run("tmux", "send-keys", "-t", driver, "C-b", "a")
		wait(func() bool { return current() == want })
	}
	if got := run(tool, "status"); got != "2 need input" {
		t.Fatal("visiting cleared an input request", got)
	}
	// Select the lobby so the real completion occurs in a background pane.
	run("tmux", "select-window", "-t", lobby)
	externalEvent("codex", id, `{"hook_event_name":"Stop"}`)
	if got := run(tool, "status"); got != "1 needs input · 1 reply" {
		t.Fatal(got)
	}
	// From the lobby, visit the pending request first, then the completion.
	// A visit consumes the reply, leaving only the pending request.
	for _, want := range []string{two, id, two} {
		run("tmux", "send-keys", "-t", driver, "C-b", "a")
		wait(func() bool { return current() == want })
	}
	wait(func() bool { return run(tool, "status") == "1 needs input" })
	run("tmux", "select-window", "-t", id)
	// A reply stays unread even if the owner left this pane on screen.
	externalEvent("codex", id, `{"hook_event_name":"UserPromptSubmit"}`)
	externalEvent("codex", id, `{"hook_event_name":"Stop"}`)
	if got := run(tool, "status"); got != "1 needs input · 1 reply" {
		t.Fatal("visible completion disappeared without a visit", got)
	}
	// Jumping to the pane already on screen changes no focus, yet still counts as a visit.
	onScreen, err := inventory()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range onScreen {
		if p.ID == id {
			run(tool, "focus", socket, run("tmux", "display", "-p", "#{pid}"), id, fmt.Sprint(p.PID), "")
		}
	}
	if got := run(tool, "status"); got != "1 needs input" {
		t.Fatal("jump to the focused pane left its reply unread", got)
	}
	// Returning with last-pane is a visit, the same as select-pane.
	side := run("tmux", "split-window", "-d", "-P", "-F", "#{pane_id}", "-t", id, "sleep 240")
	run("tmux", "select-pane", "-t", side)
	externalEvent("codex", id, `{"hook_event_name":"UserPromptSubmit"}`)
	externalEvent("codex", id, `{"hook_event_name":"Stop","last_assistant_message":"Tests passed"}`)
	if got := run(tool, "status"); got != "1 needs input · 1 reply" {
		t.Fatal(got)
	}
	run("tmux", "last-pane", "-t", id)
	wait(func() bool { return run(tool, "status") == "1 needs input" })
	run("tmux", "kill-pane", "-t", side)
	run("tmux", "select-window", "-t", lobby)
	testPicker := run("tmux", "new-window", "-d", "-P", "-F", "#{pane_id}", "-n", "attention-picker", shellQuote(tool)+" view")
	capture := func() string { return run("tmux", "capture-pane", "-p", "-t", testPicker) }
	wait(func() bool {
		view := capture()
		return strings.Contains(view, "Approve release?") && strings.Contains(view, "Reply ready") && strings.Contains(view, "Last hook:")
	})
	// Drive the inbox, editor and explicit send through the real picker.
	run("tmux", "send-keys", "-t", testPicker, "i")
	wait(func() bool {
		return strings.Contains(capture(), "MuxCrew · Inbox") && !strings.Contains(capture(), "release review")
	})
	run("tmux", "send-keys", "-t", testPicker, "i", "j", "H")
	wait(func() bool { return strings.Contains(capture(), "Since last visit") })
	run("tmux", "send-keys", "-t", testPicker, "Escape")
	wait(func() bool { return strings.Contains(capture(), "Pane preview · release review") })
	run("tmux", "send-keys", "-t", testPicker, "K")
	wait(func() bool { return run(tool, "status") == "1 needs input · 1 reply" })
	run("tmux", "send-keys", "-t", testPicker, "x")
	wait(func() bool { return run(tool, "status") == "1 needs input" })
	externalEvent("codex", id, `{"hook_event_name":"UserPromptSubmit"}`)
	run("tmux", "send-keys", "-t", testPicker, "d")
	wait(func() bool { return strings.Contains(capture(), "Save draft") })
	const draft = "Check PR #15; keep $HOME literal?"
	run("tmux", "send-keys", "-t", testPicker, "-l", "--", draft)
	// F1 opens the reference even inside an editor. A question mark stays in the draft.
	run("tmux", "send-keys", "-t", testPicker, "F1")
	wait(func() bool { return strings.Contains(capture(), "All shortcuts") })
	run("tmux", "send-keys", "-t", testPicker, "Escape")
	wait(func() bool { return strings.Contains(capture(), draft) && strings.Contains(capture(), "Save draft") })
	run("tmux", "send-keys", "-t", testPicker, "Enter", "D")
	wait(func() bool { return strings.Contains(capture(), "Send a saved draft") })
	if exists(filepath.Join(dir, id)) {
		t.Fatal("sent a draft to a working agent")
	}
	externalEvent("codex", id, `{"hook_event_name":"Stop"}`)
	wait(func() bool { return strings.Contains(capture(), "Review draft") })
	run("tmux", "send-keys", "-t", testPicker, "D")
	wait(func() bool { return strings.Contains(capture(), "Review task in") })
	run("tmux", "send-keys", "-t", testPicker, "Escape")
	wait(func() bool { return strings.Contains(capture(), "Pane preview · release review") })
	if exists(filepath.Join(dir, id)) {
		t.Fatal("cancel sent the draft")
	}
	run("tmux", "send-keys", "-t", testPicker, "D", "Enter")
	wait(func() bool {
		return strings.Contains(capture(), "Send in agent") && strings.Contains(capture(), "sample input"+draft)
	})
	if exists(filepath.Join(dir, id)) {
		t.Fatal("staging submitted the user's existing input")
	}
	run("tmux", "send-keys", "-t", testPicker, "C-u")
	run("tmux", "send-keys", "-t", testPicker, "-l", "--", draft)
	run("tmux", "send-keys", "-t", testPicker, "Enter")
	wait(func() bool { b, _ := os.ReadFile(filepath.Join(dir, id)); return string(b) == draft })
	run("tmux", "send-keys", "-t", testPicker, "F12")
	wait(func() bool { return strings.Contains(capture(), "Pane preview · release review") })
	run("tmux", "send-keys", "-t", testPicker, "x", "k")
	wait(func() bool {
		return run(tool, "status") == "1 needs input" && strings.Contains(capture(), "Pane preview · two")
	})
	run("tmux", "send-keys", "-t", testPicker, "R")
	wait(func() bool { return strings.Contains(capture(), "Rename: two") })
	run("tmux", "send-keys", "-t", testPicker, "C-u", "discard", "Escape")
	wait(func() bool { return !strings.Contains(capture(), "Rename:") })
	if got := run("tmux", "display", "-p", "-t", two, "#{window_name}"); got != "two" {
		t.Fatal("cancel renamed the window", got)
	}
	run("tmux", "send-keys", "-t", testPicker, "R", "C-u", "Enter")
	wait(func() bool { return strings.Contains(capture(), "Enter a window name") })
	const newName = "-ship #{session_name} ✓"
	run("tmux", "send-keys", "-l", "-t", testPicker, "--", newName)
	run("tmux", "send-keys", "-t", testPicker, "Enter")
	wait(func() bool {
		return run("tmux", "display", "-p", "-t", two, "#{window_name}") == newName && strings.Contains(capture(), "Renamed window and Claude session to "+newName)
	})
	titleBytes, err := os.ReadFile(transcript)
	if err != nil || !strings.Contains(string(titleBytes), `"customTitle":"-ship #{session_name} ✓"`) || strings.Count(string(titleBytes), "custom-title") != 1 {
		t.Fatalf("Claude session rename: %s, %v", titleBytes, err)
	}
	if other, err := os.ReadFile(strayTranscript); err != nil || string(other) != "{}\n" {
		t.Fatalf("renamed another Claude conversation: %s, %v", other, err)
	}
	if got := run(tool, "list"); !strings.Contains(got, newName+"\tClaude\tNeeds input") {
		t.Fatal("rename changed the waiting session", got)
	}
	run("tmux", "send-keys", "-t", testPicker, "s", "1")
	wait(func() bool { return strings.Contains(capture(), "snoozed 10m") && run(tool, "status") == "" })
	rows, err := inventory()
	if err != nil {
		t.Fatal(err)
	}
	var due int64
	for _, p := range rows {
		if p.ID == two {
			due = p.Until
		}
	}
	if due == 0 {
		t.Fatal("missing snooze deadline")
	}
	claudeEvent(hooks, `{"hook_event_name":"PostToolUse"}`)
	claudeEvent(hooks, `{"hook_event_name":"PermissionRequest","message":"A different request"}`)
	before, _ := os.ReadFile(logFile)
	run(tool, "remind", two, fmt.Sprint(due))
	after, _ := os.ReadFile(logFile)
	if string(before) != string(after) || run(tool, "status") != "1 needs input" {
		t.Fatal("old timer affected a later request")
	}
	wait(func() bool { return strings.Contains(capture(), "A different request") })
	run("tmux", "send-keys", "-t", testPicker, "s", "2")
	wait(func() bool { return strings.Contains(capture(), "snoozed 30m") })
	rows, err = inventory()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range rows {
		if p.ID == two {
			due = p.Until
		}
	}
	run(tool, "remind", two, fmt.Sprint(due))
	if run(tool, "status") != "1 needs input" {
		t.Fatal("snooze did not resume")
	}
	if runtime.GOOS == "darwin" {
		delivered, _ := os.ReadFile(logFile)
		if !strings.Contains(string(delivered[len(after):]), newName+" · Claude") {
			t.Fatal("reminder did not use the renamed window")
		}
		if strings.Count(string(delivered[len(after):]), "Needs input") != 1 {
			t.Fatal("expected exactly one reminder")
		}
		run(tool, "remind", two, fmt.Sprint(due))
		duplicate, _ := os.ReadFile(logFile)
		if string(delivered) != string(duplicate) {
			t.Fatal("reminder repeated")
		}
	}

	// Deliver both notifications to a recording desktop backend, then execute
	// the emitted click action with no inherited tmux or interactive PATH.
	serverPID := run("tmux", "display", "-p", "#{pid}")
	target := func() Pane {
		rows, err := inventory()
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range rows {
			if p.ID == two {
				return p
			}
		}
		t.Fatal("missing target")
		return Pane{}
	}
	agentPID := fmt.Sprint(target().PID)
	if runtime.GOOS == "darwin" {
		stub := `#!/bin/sh
printf '%s\n' "$@" > "$MUXCREW_CLICK_LOG.args"
while [ "$#" -gt 0 ]; do
    if [ "$1" = -execute ]; then printf '%s' "$2" > "$MUXCREW_CLICK_LOG"; exit 0; fi
    shift
done
exit 1
`
		if err := os.WriteFile(notifier, []byte(stub), 0700); err != nil {
			t.Fatal(err)
		}
		for _, kind := range []string{"Stop", "PermissionRequest"} {
			claudeEvent(hooks, fmt.Sprintf(`{"hook_event_name":%q}`, kind))
			action, err := os.ReadFile(clickFile)
			if err != nil {
				t.Fatal(err)
			}
			argv, err := os.ReadFile(clickFile + ".args")
			if err != nil {
				t.Fatal(err)
			}
			sound := map[string]string{"Stop": "Pop", "PermissionRequest": "default"}[kind]
			if !strings.Contains("\n"+string(argv), "\n-sound\n"+sound+"\n") {
				t.Fatalf("%s notification sound: %s", kind, argv)
			}
			run("tmux", "rename-window", "-t", two, "renamed after delivery")
			run("tmux", "select-window", "-t", lobby)
			c := exec.Command("/bin/sh", "-c", string(action))
			c.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + os.Getenv("HOME")}
			if out, err := c.CombinedOutput(); err != nil {
				t.Fatalf("notification action: %s %v", out, err)
			}
			if current() != two {
				t.Fatal("notification clicked the wrong pane")
			}
			if err = os.Remove(clickFile); err != nil {
				t.Fatal(err)
			}
		}
	}
	run("tmux", "select-window", "-t", lobby)
	run(tool, "focus", socket, serverPID, two, agentPID, "")
	if current() != two {
		t.Fatal("could not navigate from the alert")
	}
	run("tmux", "select-window", "-t", lobby)
	if err := focusAlert(server(socket), "other-server", two, agentPID, ""); err == nil || current() != lobby {
		t.Fatal("stale alert switched clients")
	}
	run("tmux", "kill-pane", "-t", two)
	if err := focusAlert(server(socket), serverPID, two, agentPID, ""); err == nil || current() != lobby {
		t.Fatal("closed pane alert switched clients")
	}

}
func TestHooksPreserveOtherTools(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	original := `{"theme":"dark","hooks":{"Stop":[{"hooks":[{"type":"command","command":"other-tool"}]}]}}`
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	for _, install := range []bool{true, true, false, false} {
		if err := editHooks(path, "claude", install); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "other-tool") || !strings.Contains(string(data), "\"dark\"") || strings.Contains(string(data), "muxcrew-managed") {
		t.Fatalf("unexpected remaining hooks: %s", data)
	}
	// Contract: remove undoes install, so a file install created is gone again.
	fresh := filepath.Join(t.TempDir(), "hooks.json")
	for _, install := range []bool{true, false} {
		if err := editHooks(fresh, "codex", install); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(fresh); !os.IsNotExist(err) {
		t.Fatalf("hooks file left after removal: %v", err)
	}
	if err := os.WriteFile(path, []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := editHooks(path, "claude", true); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatal("expected parse error")
	}
}
