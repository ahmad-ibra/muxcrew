package main

import (
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

const interactionPrefix = "__muxcrew_popup_"

var pickerAccent = tcell.StyleDefault.Foreground(tcell.NewHexColor(0x76d6d2))

type view struct {
	screen                   tcell.Screen
	rows                     []Pane
	selected                 int
	livePreview              []previewLine // Last live frame, retained while saving a rename.
	previewLines             []previewLine // Snapshot while scrolling; nil follows live output.
	previewUp, previewLeft   int
	message, client, session string
	snoozeTarget             *Pane
	resume                   *resumeDialog
	rename                   *renameEditor
}

func (v *view) line(x, y, limit int, s string, style tcell.Style) {
	for _, r := range clean(s) {
		width := runewidth.RuneWidth(r)
		if width == 0 {
			continue
		}
		if x+width > limit {
			return
		}
		v.screen.SetContent(x, y, r, nil, style)
		x += width
	}
}
func (v *view) resetPreview() {
	v.previewLines = nil
	v.previewLeft, v.previewUp = 0, 0
}

func (v *view) refresh() {
	selected := ""
	if v.selected < len(v.rows) {
		selected = v.rows[v.selected].ID
	}
	var rows []Pane
	var err error
	v.wait("Refreshing agents", func() { rows, err = inventory() })
	if err != nil {
		v.message = err.Error()
		return
	}
	v.rows = rows
	if !v.selectPane(selected) {
		v.selected = 0
		v.resetPreview()
	}
}
func (v *view) selectPane(id string) bool {
	for i, p := range v.rows {
		if p.ID == id {
			v.selected = i
			return true
		}
	}
	return false
}

func (v *view) draw() {
	if v.resume != nil {
		v.drawResume()
		return
	}
	lines := v.previewLines
	if lines == nil && v.selected < len(v.rows) {
		if v.rename == nil || v.rename.result == nil {
			id := v.rows[v.selected].ID
			v.wait("Loading pane preview", func() {
				raw, _ := preview(id)
				v.livePreview = previewRows(raw)
			})
		}
		lines = v.livePreview
	}
	s := v.screen
	s.Clear()
	w, h := s.Size()
	plain := tcell.StyleDefault
	accent := pickerAccent
	muted := plain.Foreground(tcell.NewHexColor(0x929fb4))
	selectedBG := tcell.NewHexColor(0x32445a)
	v.line(1, 0, w, "MuxCrew", accent.Bold(true))
	// Reserve space for the status on narrow terminals.
	agentX := max(1, min(31, w-21))
	statusX := min(w, agentX+10)
	v.line(1, 2, agentX-1, "WINDOW / PANE", muted.Bold(true))
	v.line(agentX, 2, statusX-1, "AGENT", muted.Bold(true))
	v.line(statusX, 2, w, "STATUS", muted.Bold(true))
	v.line(statusX+13, 2, w, "DETAILS", muted.Bold(true))
	now := time.Now().UnixNano()
	height := max(1, min(len(v.rows), (h-7)/2))
	start := max(0, v.selected-height+1)
	for i := start; i < len(v.rows) && i < start+height; i++ {
		p := v.rows[i]
		style := plain
		y := 3 + i - start
		if i == v.selected {
			style = style.Foreground(tcell.NewHexColor(0xf0f5ff)).Background(selectedBG)
			for x := 0; x < w; x++ {
				s.SetContent(x, y, ' ', nil, style)
			}
			s.SetContent(0, y, '▸', nil, accent.Background(selectedBG))
		}
		status := style
		switch p.State {
		case "Tracking":
			status = status.Foreground(tcell.NewHexColor(0xd2b5fa))
		case "Idle":
			status = status.Foreground(tcell.NewHexColor(0xafc1cb))
		case "Needs input":
			status = status.Foreground(tcell.NewHexColor(0xffcb75)).Bold(true)
		case "Working":
			status = status.Foreground(tcell.NewHexColor(0x83c5ff))
		case "Finished":
			status = status.Foreground(tcell.NewHexColor(0x8dd4a8))
		}
		v.line(1, y, agentX-1, p.Window+"  "+p.Target(), style)
		v.line(agentX, y, statusX-1, p.Agent, style)
		v.line(statusX, y, w, p.State, status)
		v.line(statusX+13, y, w, p.context(now), style)
	}
	if len(v.rows) == 0 {
		v.line(1, 3, w, "No Claude Code or Codex panes found.", plain)
	}
	if v.selected < len(v.rows) {
		y := height + 4
		label := "Pane preview"
		if v.previewLines != nil {
			label += " (scrollback)"
		}
		label += " · " + v.rows[v.selected].Window + " · " + v.rows[v.selected].health(now)
		for x := 0; x < w; x++ {
			s.SetContent(x, y, ' ', nil, plain.Background(tcell.NewHexColor(0x263142)))
		}
		v.line(1, y, w, label, accent.Background(tcell.NewHexColor(0x263142)).Bold(true))
		n := max(0, h-y-4)
		v.previewUp = min(v.previewUp, max(0, len(lines)-n))
		end := len(lines) - v.previewUp
		visible := lines[max(0, end-n):end]
		maxWidth := 0
		for _, l := range visible {
			maxWidth = max(maxWidth, l.width)
		}
		v.previewLeft = min(v.previewLeft, max(0, maxWidth-max(0, w-1)))
		for i, l := range visible {
			l.draw(s, 1, y+1+i, w, v.previewLeft)
		}
	}
	s.HideCursor()
	if v.rename != nil {
		v.drawRename(w, h, accent)
		s.Show()
		return
	}
	message := v.message
	if v.snoozeTarget != nil {
		message = "Snooze " + v.snoozeTarget.Window + "  ·  1: 10 min  2: 30 min  Esc: cancel"
	}
	if message == "" && v.selected < len(v.rows) {
		message = v.rows[v.selected].context(now)
	}
	v.line(1, h-2, w, message, plain.Foreground(tcell.ColorYellow))
	hints := []string{"j/k select", "S resume", "h/l pan", "Tab scrollback", "Enter jump", "r interact", "R rename", "0–9 window", "q close"}

	if v.previewLines != nil {
		hints = []string{"h/j/k/l scroll", "Tab back", "Enter jump", "r interact", "R rename", "q close"}
	}
	if v.selected < len(v.rows) && v.rows[v.selected].State == "Needs input" {
		hints = append([]string{"s snooze"}, hints...)
	}
	// Narrow popups drop hints from the right but always keep the exit.
	for len(hints) > 1 && runewidth.StringWidth(strings.Join(hints, "  ")) > w-1 {
		hints = append(hints[:len(hints)-2], hints[len(hints)-1])
	}
	v.line(1, h-1, w, strings.Join(hints, "  "), accent)
	s.Show()
}

var newScreen = tcell.NewScreen

func dashboard(client string) error {
	screen, err := newScreen()
	if err != nil {
		return err
	}
	if err = screen.Init(); err != nil {
		return err
	}
	defer screen.Fini()
	v := view{screen: screen}
	var activePane string
	v.wait("Opening picker", func() {
		if client == "" {
			client, _ = tm("display-message", "-p", "#{client_name}")
		}
		// Query the invoking client explicitly: the popup environment may be
		// inherited from another pane or another client on this server.
		clients, _ := tm("list-clients", "-F", "#{client_name}\t#{pane_id}\t#{session_name}")
		for _, line := range strings.Split(clients, "\n") {
			f := strings.SplitN(line, "\t", 3)
			if len(f) == 3 && f[0] == client {
				activePane, v.session = f[1], f[2]
				break
			}
		}
		v.client = client
	})
	v.refresh()
	v.selectPane(activePane)
	v.draw()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				_ = screen.PostEvent(tcell.NewEventInterrupt(nil))
			}
		}
	}()
	for {
		event := screen.PollEvent()
		if edit := v.rename; edit != nil && edit.result != nil {
			select {
			case message := <-edit.result:
				v.rename = nil
				ticker.Reset(time.Second)
				v.refresh()
				v.message = message
				v.draw()
			default:
				switch event.(type) {
				case *tcell.EventInterrupt:
					edit.frame++
					v.showProgress("Renaming to "+string(edit.name), edit.frame)
				case *tcell.EventResize:
					screen.Sync()
					v.draw()
				}
			}
			continue
		}
		switch e := event.(type) {
		case *tcell.EventInterrupt:
			if v.resume != nil {
				continue
			}
			v.refresh()
		case *tcell.EventResize:
			screen.Sync()
		case *tcell.EventKey:
			if v.resume != nil {
				v.resumeKey(e)
				v.draw()
				continue
			}
			if v.rename != nil {
				v.editName(e)
				if v.rename != nil && v.rename.result != nil {
					ticker.Reset(spinnerInterval)
				}
				v.draw()
				continue
			}
			if v.snoozeTarget != nil {
				if e.Rune() == '1' || e.Rune() == '2' {
					minutes := 10
					if e.Rune() == '2' {
						minutes = 30
					}
					var err error
					v.wait("Snoozing "+v.snoozeTarget.Window, func() { err = snooze(*v.snoozeTarget, minutes) })
					if err != nil {
						v.message = err.Error()
					} else {
						v.message = ""
					}
					v.refresh()
				}
				v.snoozeTarget = nil
				v.draw()
				continue
			}
			key := e.Key()
			if key == tcell.KeyRune {
				switch e.Rune() {
				case 'h':
					key = tcell.KeyLeft
				case 'j':
					key = tcell.KeyDown
				case 'k':
					key = tcell.KeyUp
				case 'l':
					key = tcell.KeyRight
				}
			}
			switch key {
			case tcell.KeyEscape, tcell.KeyCtrlC:
				return nil
			case tcell.KeyLeft:
				v.previewLeft = max(0, v.previewLeft-1)
			case tcell.KeyRight:
				v.previewLeft++
			case tcell.KeyTab:
				if v.previewLines != nil {
					v.resetPreview()
				} else if v.selected < len(v.rows) {
					id := v.rows[v.selected].ID
					v.wait("Loading scrollback", func() {
						raw, err := tm("capture-pane", "-p", "-e", "-S", "-", "-t", id)
						if err != nil {
							v.message = err.Error()
						} else {
							v.previewLines = previewRows(raw)
						}
					})
				}
			case tcell.KeyUp:
				if v.previewLines != nil {
					v.previewUp++
				} else if v.selected > 0 {
					v.resetPreview()
					v.message = ""
					v.selected--
				}
			case tcell.KeyDown:
				if v.previewLines != nil {
					v.previewUp = max(0, v.previewUp-1)
				} else if v.selected+1 < len(v.rows) {
					v.resetPreview()
					v.message = ""
					v.selected++
				}
			case tcell.KeyEnter:
				if v.selected < len(v.rows) {
					return v.jump(v.rows[v.selected])
				}
			case tcell.KeyRune:
				switch r := e.Rune(); {
				case r == 'S':
					v.openResume()
				case r == 'R' && v.selected < len(v.rows):
					p := v.rows[v.selected]
					name := []rune(p.Window)
					v.rename = &renameEditor{target: p, name: name, cursor: len(name)}
					v.message = ""
				case r == 's' && v.selected < len(v.rows):
					p := v.rows[v.selected]
					if p.State == "Needs input" {
						v.snoozeTarget = &p
						v.message = ""
					} else {
						v.message = "Only input requests can be snoozed"
					}
				case r == 'q':
					return nil
				case r == 'r' && v.selected < len(v.rows):
					if err := v.interact(v.rows[v.selected]); err != nil {
						return err
					}
					v.resetPreview()
					v.refresh()
				case r >= '0' && r <= '9':
					for _, p := range v.rows {
						if p.Session == v.session && p.Index == string(r) {
							return v.jump(p)
						}
					}
					v.message = "No agent in that window"
				}
			}
		}
		v.draw()
	}
}
func (v *view) jump(p Pane) error {
	var err error
	v.wait("Switching to "+p.Window, func() { err = server("").jump(v.client, p) })
	return err
}

func (s server) jump(client string, p Pane) error {
	_, err := s.run("switch-client", "-c", client, "-t", p.SessionID, ";", "select-window", "-t", p.SessionID+":"+p.WindowID, ";", "select-pane", "-t", p.ID)
	return err
}

// A grouped session shares the real windows. The popup gets its own client
// and current-window selection; detaching returns to the picker.
func prepareInteraction(p Pane) (socket, id string, err error) {
	socket, err = tm("display-message", "-p", "#{socket_path}")
	if err != nil {
		return socket, id, err
	}
	name := fmt.Sprintf("%s%d_%d", interactionPrefix, os.Getpid(), time.Now().UnixNano())
	id, err = tm("new-session", "-d", "-P", "-F", "#{session_id}", "-s", name, "-t", "="+p.Session)
	if err != nil {
		return socket, id, err
	}
	if _, err = tm("select-window", "-t", id+":"+p.Index); err != nil {
		return socket, id, err
	}
	if _, err = tm("select-pane", "-t", p.ID); err != nil {
		return socket, id, err
	}
	// A root binding keeps F12 available even while an agent is reading input,
	// and leaves mouse and other root bindings working. Elsewhere F12 passes through.
	if _, err = tm("bind-key", "-n", "F12", "if-shell", "-F", "#{m:"+interactionPrefix+"*,#{session_name}}", "detach-client", "send-keys F12", ";",
		"set-option", "-t", id, "status", "on", ";",
		"set-option", "-t", id, "status-style", "fg=#dbe1ec,bg=#263142", ";",
		"set-option", "-t", id, "status-format[0]", "#[bold,fg=#76d6d2] F12  Back to picker   #[default]MuxCrew · Interactive · #{window_name}"); err != nil {
		return socket, id, err
	}
	return socket, id, nil
}

func (v *view) interact(p Pane) error {
	var socket, id string
	var err error
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(signals)
	v.wait("Opening "+p.Window, func() { socket, id, err = prepareInteraction(p) })
	cleanup := func() {
		if id != "" {
			tm("kill-session", "-t", id)
		}
	}
	if err != nil {
		v.wait("Returning to picker", cleanup)
		v.message = err.Error()
		return nil
	}
	if err := v.screen.Suspend(); err != nil {
		cleanup()
		return err
	}
	attachErr := attachInteraction(socket, id, signals)
	if err := v.screen.Resume(); err != nil {
		cleanup()
		return err
	}
	v.wait("Returning to picker", cleanup)
	if attachErr != nil {
		v.message = attachErr.Error()
	}
	return nil
}

func attachInteraction(socket, id string, signals <-chan os.Signal) error {
	attach := exec.Command("tmux", "-S", socket, "attach-session", "-f", "ignore-size", "-t", id)
	attach.Stdin = os.Stdin
	attach.Stdout = os.Stdout
	attach.Stderr = os.Stderr
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TMUX=") && !strings.HasPrefix(v, "TMUX_PANE=") {
			attach.Env = append(attach.Env, v)
		}
	}
	if err := attach.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- attach.Wait() }()
	select {
	case err := <-done:
		return err
	case <-signals:
		tm("kill-session", "-t", id)
		os.Exit(1)
		return nil
	}
}
