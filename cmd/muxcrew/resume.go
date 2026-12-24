package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/gdamore/tcell/v2"
)

const (
	resumeReady   = "Ready"
	resumeChoose  = "Choose conversation"
	resumeRunning = "Already running"
	resumeBusy    = "Occupied"
	resumeJobs    = "Shell has jobs"
	resumeRepeat  = "Duplicate"
)

type resumeRow struct {
	p      recoveryPane
	a      savedAgent
	status string
}

func resumePlan() ([]resumeRow, error) {
	live, err := inventory()
	if err != nil {
		return nil, err
	}
	layout, err := recoveryLayout()
	if err != nil {
		return nil, err
	}
	tree, err := processTree()
	if err != nil {
		return nil, err
	}
	byID := map[string]Pane{}
	type conversation struct{ agent, profile, thread string }
	running := map[conversation]bool{}
	for _, v := range live {
		byID[v.ID] = v
		if v.Thread != "" {
			running[conversation{v.Agent, v.StoreDir, v.Thread}] = true
		}
	}
	var rows []resumeRow
	planned := map[conversation]bool{}
	seen := map[string]bool{}
	for _, p := range layout {
		if seen[p.id] {
			continue
		}
		seen[p.id] = true
		a, ok := p.saved()
		status := resumeBusy
		if v, active := byID[p.id]; active {
			a = savedAgent{Agent: v.Agent, Thread: v.Thread}
			status = resumeRunning
			forgetSaved(p)
		} else if !ok {
			continue
		} else if a.Thread != "" && running[conversation{a.Agent, a.StoreDir, a.Thread}] {
			status = resumeRunning
		} else if status = shellStatus(p, tree); status == resumeReady {
			key := conversation{a.Agent, a.StoreDir, a.Thread}
			switch {
			case a.Thread == "":
				status = resumeChoose
			case planned[key]:
				status = resumeRepeat
			default:
				planned[key] = true
			}
		}
		rows = append(rows, resumeRow{p, a, status})
	}
	return rows, nil
}

func shellCommand(name string) bool {
	switch name {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "tcsh", "csh":
		return true
	default:
		return false
	}
}
func shellStatus(p recoveryPane, tree map[int][]process) string {
	if !shellCommand(p.command) {
		return resumeBusy
	}
	for _, children := range tree {
		for _, proc := range children {
			if proc.pid != p.pid {
				continue
			}
			if proc.group != proc.fg || !shellCommand(strings.TrimPrefix(filepath.Base(proc.name), "-")) {
				return resumeBusy
			}
			for _, child := range tree[p.pid] {
				if child.fg == proc.fg {
					return resumeJobs
				}
			}
			return resumeReady
		}
	}
	return resumeBusy
}

func ready(r resumeRow) bool { return r.status == resumeReady || r.status == resumeChoose }

func launchSelected(plan []resumeRow) string {
	s, err := localServer()
	if err != nil {
		return err.Error()
	}
	started, skipped, failed := 0, 0, 0
	var firstErr error
	err = s.locked(func(_ []Pane) error {
		fresh, err := resumePlan()
		if err != nil {
			return err
		}
		current := map[string]resumeRow{}
		for _, r := range fresh {
			current[r.p.id] = r
		}
		for _, r := range plan {
			if !ready(r) {
				continue
			}
			if now, ok := current[r.p.id]; !ok || r != now {
				skipped++
				continue
			}
			launched, err := launchRestored(s, r)
			switch {
			case err != nil:
				failed++
				if firstErr == nil {
					firstErr = err
				}
			case launched:
				started++
			default:
				skipped++
			}
		}
		return nil
	})
	if err != nil {
		return err.Error()
	}
	result := fmt.Sprintf("%d launched · %d changed or busy", started, skipped)
	if firstErr != nil {
		result += fmt.Sprintf(" · %d failed: %s", failed, firstErr)
	}
	return result
}

func launchRestored(s server, r resumeRow) (bool, error) {
	exe, err := os.Executable()
	if err != nil {
		return false, err
	}
	// tmux parses the inner command itself. Double quotes protect its token
	// boundaries and the executable is passed directly to exec, with argv.
	quoted := "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "$", "\\$").Replace(exe) + "\""
	id := r.p.id
	guard := fmt.Sprintf("#{&&:#{==:#{pane_pid},%d},#{&&:#{==:#{pane_current_command},%s},#{==:#{pane_in_mode},0}}}", r.p.pid, r.p.command)
	out, err := s.run("if-shell", "-F", "-t", id, guard,
		"respawn-pane -k -t "+id+" -- "+quoted+" resume-here ; display-message -p launched",
		"display-message -p occupied")
	return out == "launched", err
}

// The helper is the foreground process in the restored pane. It invokes the
// provider with argv and returns the user to a login shell when it exits.
func resumeHere() error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	// The terminal sends Ctrl-C to the entire foreground group. Let the
	// agent handle it without also terminating its supervising process.
	interrupts := make(chan os.Signal, 1)
	signal.Notify(interrupts, os.Interrupt, syscall.SIGQUIT)
	err := runSavedAgent()
	signal.Stop(interrupts)
	if err != nil {
		fmt.Fprintln(os.Stderr, "MuxCrew:", err)
	}
	return syscall.Exec(shell, []string{"-" + filepath.Base(shell)}, os.Environ())
}

func runSavedAgent() error {
	id := os.Getenv("TMUX_PANE")
	if id == "" {
		return fmt.Errorf("missing tmux pane")
	}
	raw, err := tm("show-options", "-pqv", "-t", id, recoveryOption)
	if err != nil {
		return err
	}
	var a savedAgent
	if json.Unmarshal([]byte(raw), &a) != nil || !validAgent(a) {
		return fmt.Errorf("saved agent unavailable")
	}
	program, flag, profile := "codex", "resume", "CODEX_HOME"
	if a.Agent == "Claude" {
		program, flag, profile = "claude", "--resume", "CLAUDE_CONFIG_DIR"
	}
	args := []string{flag}
	if a.Thread != "" {
		args = append(args, a.Thread)
	}
	c := exec.Command(program, args...)
	c.Dir = a.Dir
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if a.StoreDir != "" {
		c.Env = append(os.Environ(), profile+"="+a.StoreDir)
	}
	if err = c.Run(); err != nil {
		return err
	}
	_, err = tm("set-option", "-pu", "-t", id, recoveryOption)
	return err
}

type resumeDialog struct {
	rows   []resumeRow
	scroll int
}

func (v *view) openResume() {
	var rows []resumeRow
	var err error
	v.wait("Finding saved agents", func() { rows, err = resumePlan() })
	if err != nil {
		v.message = err.Error()
		return
	}
	v.resume = &resumeDialog{rows: rows}
}

func (v *view) drawResume() {
	s := v.screen
	s.Clear()
	w, h := s.Size()
	v.line(1, 0, w, "Resume saved agents", pickerAccent.Bold(true))
	d := v.resume
	n, running := 0, 0
	for _, r := range d.rows {
		if ready(r) {
			n++
		}
		if r.status == resumeRunning {
			running++
		}
	}
	v.line(1, 2, w, fmt.Sprintf("%d ready to resume · %d already running", n, running), tcell.StyleDefault.Bold(true))
	visible := max(0, h-6) // Four header rows and two footer rows.
	d.scroll = min(d.scroll, max(0, len(d.rows)-max(1, visible)))
	for i, r := range d.rows[d.scroll:] {
		if i >= visible {
			break
		}
		style := tcell.StyleDefault
		if ready(r) {
			style = pickerAccent
		}
		v.line(1, i+4, w, fmt.Sprintf("%-20s  %-6s  %s  %s:%s.%s", r.status, r.a.Agent, r.p.window, r.p.Session, r.p.Index, r.p.Number), style)
	}
	if len(d.rows) == 0 {
		v.line(1, 4, w, "No saved agent panes. Restore your tmux layout first.", tcell.StyleDefault)
	}
	v.drawResumeFooter(w, h, n > 0, len(d.rows) > visible)
	s.HideCursor()
	s.Show()
}

func (v *view) drawResumeFooter(w, h int, canResume, scrollable bool) {
	if canResume && h >= 2 {
		note := "Resuming clears unsubmitted input in idle shells."
		if w-2 < len(note) {
			note = "Unsaved shell input is cleared."
		}
		if w-2 < len(note) {
			note = "Clears typed input."
		}
		if w-2 >= len(note) {
			v.line(1, h-2, w, note, footerText)
		}
	}
	primary := shortcut{}
	if canResume {
		label := "Resume agents"
		if w < 34 {
			label = "Resume"
		}
		primary = shortcut{"Enter", label}
	}
	var scroll []shortcut
	if scrollable {
		scroll = []shortcut{{"j/k", "Scroll"}}
	}
	v.actionBar(primary, shortcut{"Esc", "Back"}, false, scroll...)

}

func (v *view) resumeKey(e *tcell.EventKey) {
	d := v.resume
	switch {
	case e.Key() == tcell.KeyEnter:
		v.resume = nil
		v.wait("Resuming agents", func() { v.message = launchSelected(d.rows) })
		v.refresh()
	case e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyCtrlC || e.Rune() == 'q':
		v.resume = nil
	case e.Key() == tcell.KeyDown || e.Rune() == 'j':
		d.scroll++
	case e.Key() == tcell.KeyUp || e.Rune() == 'k':
		d.scroll = max(0, d.scroll-1)
	}
}
