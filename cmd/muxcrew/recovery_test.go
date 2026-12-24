package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestResumeAfterRestore(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("requires tmux")
	}
	dir := t.TempDir()
	sockDir, err := os.MkdirTemp("/tmp", "muxcrew-resume-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(sockDir)
	socket := filepath.Join(sockDir, "server")
	t.Setenv("TMUX", socket+",0,0")
	t.Setenv("MUXCREW_TEST_RESUMES", dir)
	dir, err = filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	t.Setenv("SHELL", "/bin/sh")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"codex", "claude"} {
		// Copy so ps reports each provider's own executable name.
		b, err := os.ReadFile(exe)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, agent), b, 0700); err != nil {
			t.Fatal(err)
		}
	}
	run := func(args ...string) string {
		t.Helper()
		b, err := tm(args...)
		if err != nil {
			t.Fatal(args, err)
		}
		return b
	}
	run("-f", "/dev/null", "new-session", "-d", "-s", "dev", "-n", "epic", "-c", dir, "/bin/sh")
	defer tm("kill-server")
	run("set", "-g", "@resurrect-dir", dir)
	run("set", "-g", "default-shell", "/bin/sh")
	other := filepath.Join(dir, "other")
	if err = os.Mkdir(other, 0700); err != nil {
		t.Fatal(err)
	}
	if err = beforeRestore(); err != nil {
		t.Fatal(err)
	}
	run("new-window", "-d", "-n", "epic-new", "-c", dir)
	run("kill-window", "-t", "dev:epic")
	run("move-window", "-s", "dev:epic-new", "-t", "dev:0")
	run("rename-window", "-t", "dev:0", "epic")
	run("select-window", "-t", "dev:0")
	first := run("display", "-p", "-t", "dev:epic", "#{pane_id}")
	second := run("splitw", "-dP", "-F", "#{pane_id}", "-c", other)
	third := run("splitw", "-dP", "-t", second, "-F", "#{pane_id}", "-c", dir)
	fourth := run("new-window", "-dP", "-F", "#{pane_id}", "-n", "unrelated", "sleep", "60")
	const id = "12345678-1234-1234-1234-123456789abc"
	paneLine := func(n int, cwd, agent string) string {
		return fmt.Sprintf("pane\tdev\t0\t1\t:*\t%d\ttitle\t:%s\t0\t%s\t:\n", n, cwd, agent)
	}
	a := savedAgent{location: location{"dev", "0", "0"}, Agent: "Codex", Window: "codex", Thread: id, Dir: dir, StoreDir: dir}
	b, _ := json.Marshal(a)
	layout := "window\tdev\t0\t:codex\n" + paneLine(0, dir, "codex") + paneLine(1, other, "claude") + paneLine(2, dir, "codex") + "muxcrew\t" + string(b) + "\n"
	path := filepath.Join(dir, "last")
	if err = os.WriteFile(path, []byte(layout), 0600); err != nil {
		t.Fatal(err)
	}
	if err = markRestored(); err != nil {
		t.Fatal(err)
	}
	if opt := run("show", "-pqv", "-t", fourth, recoveryOption); opt != "" {
		t.Fatalf("marked unrelated pane: %s", opt)
	}
	var plan []resumeRow
	waitFor := func(cond func() bool) {
		t.Helper()
		for i := 0; i < 80; i++ {
			if cond() {
				return
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("timed out waiting for tmux")
	}
	waitFor(func() bool {
		plan, err = resumePlan()
		return err == nil && len(plan) == 3 && ready(plan[0]) && ready(plan[1]) && ready(plan[2])
	})
	if plan[0].status != resumeReady || plan[1].status != resumeChoose {
		t.Fatal(plan)
	}
	if err = checkpointAgents(path); err != nil {
		t.Fatal(err)
	}
	backup, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	a.Window = "epic"
	if got := restoredAgents(string(backup))[a.location]; got != a {
		t.Fatalf("subsequent save lost conversation: %+v", got)
	}
	run("send-keys", "-t", third, "sleep 90", "Enter")
	waitFor(func() bool { return run("display", "-p", "-t", third, "#{pane_current_command}") == "sleep" })
	if msg := launchSelected(plan); msg != "2 launched · 1 changed or busy" {
		t.Fatal(msg)
	}
	for _, check := range []struct{ pane, want string }{{first, "codex\n" + dir + "\n" + dir + "\nresume\n" + id}, {second, "claude\n" + other + "\n" + os.Getenv("CLAUDE_CONFIG_DIR") + "\n--resume"}} {
		waitFor(func() bool { b, _ := os.ReadFile(filepath.Join(dir, check.pane)); return string(b) == check.want })
	}
	if got := run("display", "-p", "-t", second, "#{pane_current_path}"); got != other {
		t.Fatalf("resumed pane left its directory: %s", got)
	}
	if got := launchSelected(plan); !strings.HasPrefix(got, "0 launched") {
		t.Fatal(got)
	}
	if got := run("display", "-p", "-t", third, "#{pane_current_command}"); got != "sleep" {
		t.Fatal("busy pane was changed", got)
	}
}
