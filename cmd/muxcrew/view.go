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

type view struct {
	screen                   tcell.Screen
	rows                     []Pane
	selected                 int
	previewLines             []string // Snapshot while scrolling; nil follows live output.
	previewUp, previewLeft   int
	message, client, session string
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
	rows, err := inventory()
	if err != nil {
		v.message = err.Error()
		return
	}
	v.rows = rows
	v.selected = 0
	for i, p := range rows {
		if p.ID == selected {
			v.selected = i
			return
		}
	}
	v.resetPreview()
}
func (v *view) draw() {
	s := v.screen
	s.Clear()
	w, h := s.Size()
	plain := tcell.StyleDefault
	accent := plain.Foreground(tcell.ColorAqua)
	v.line(1, 0, w, "MuxCrew", accent.Bold(true))
	v.line(1, 2, w, "WINDOW / PANE                 AGENT     STATUS", plain.Bold(true))
	height := max(1, (h-7)/2)
	start := max(0, v.selected-height+1)
	for i := start; i < len(v.rows) && i < start+height; i++ {
		p := v.rows[i]
		style := plain
		if p.State == "Needs input" {
			style = style.Foreground(tcell.ColorYellow)
		} else if p.State == "Finished" {
			style = style.Foreground(tcell.ColorGreen)
		}
		if i == v.selected {
			style = style.Reverse(true)
		}
		y := 3 + i - start
		v.line(1, y, min(w, 30), p.Window+"  "+p.Target(), style)
		v.line(31, y, min(w, 40), p.Agent, style)
		v.line(41, y, w, p.State, style)
	}
	if len(v.rows) == 0 {
		v.line(1, 3, w, "No Claude Code or Codex panes found.", plain)
	}
	if v.selected < len(v.rows) {
		y := height + 4
		label := "Pane preview"
		lines := v.previewLines
		if lines == nil {
			raw, _ := preview(v.rows[v.selected].ID)
			lines = previewRows(raw)
		} else {
			label += " (scrollback)"
		}
		v.line(1, y, w, label, accent)
		n := max(0, h-y-4)
		v.previewUp = min(v.previewUp, max(0, len(lines)-n))
		end := len(lines) - v.previewUp
		visible := lines[max(0, end-n):end]
		maxWidth := 0
		for _, l := range visible {
			maxWidth = max(maxWidth, runewidth.StringWidth(l))
		}
		v.previewLeft = min(v.previewLeft, max(0, maxWidth-max(0, w-1)))
		for i, l := range visible {
			v.line(1, y+1+i, w, runewidth.TruncateLeft(l, v.previewLeft, ""), plain)
		}
	}
	v.line(1, h-2, w, v.message, plain.Foreground(tcell.ColorYellow))
	help := "j/k select  h/l pan  Tab scrollback  Enter jump  r interact  0–9 window  q close"
	if v.previewLines != nil {
		help = "h/j/k/l scroll  Tab back  Enter jump  r interact  q close"
	}
	v.line(1, h-1, w, help, accent)
	s.Show()
}
func previewRows(raw string) []string {
	return strings.Split(strings.TrimRight(raw, " \n"), "\n")
}

func dashboard(client string) error {
	if client == "" {
		client, _ = tm("display-message", "-p", "#{client_name}")
	}
	session, _ := tm("display-message", "-p", "-c", client, "#{client_session}")
	screen, err := tcell.NewScreen()
	if err != nil {
		return err
	}
	if err = screen.Init(); err != nil {
		return err
	}
	defer screen.Fini()
	v := view{screen: screen, client: client, session: session}
	v.refresh()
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
		switch e := event.(type) {
		case *tcell.EventInterrupt:
			v.refresh()
		case *tcell.EventResize:
			screen.Sync()
		case *tcell.EventKey:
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
					raw, err := tm("capture-pane", "-p", "-S", "-", "-t", v.rows[v.selected].ID)
					if err != nil {
						v.message = err.Error()
					} else {
						v.previewLines = previewRows(raw)
					}
				}
			case tcell.KeyUp:
				if v.previewLines != nil {
					v.previewUp++
				} else if v.selected > 0 {
					v.resetPreview()
					v.selected--
				}
			case tcell.KeyDown:
				if v.previewLines != nil {
					v.previewUp = max(0, v.previewUp-1)
				} else if v.selected+1 < len(v.rows) {
					v.resetPreview()
					v.selected++
				}
			case tcell.KeyEnter:
				if v.selected < len(v.rows) {
					return v.jump(v.rows[v.selected])
				}
			case tcell.KeyRune:
				switch r := e.Rune(); {
				case r == 'q':
					return nil
				case r == 'r' && v.selected < len(v.rows):
					if err := screen.Suspend(); err != nil {
						return err
					}
					err := interact(v.rows[v.selected])
					if e := screen.Resume(); e != nil {
						return e
					}
					if err != nil {
						v.message = err.Error()
					}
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
	if _, err := tm("switch-client", "-c", v.client, "-t", "="+p.Session); err != nil {
		return err
	}
	if _, err := tm("select-window", "-t", "="+p.Session+":"+p.Index); err != nil {
		return err
	}
	_, err := tm("select-pane", "-t", p.ID)
	return err
}

// A grouped session shares the real windows. The popup gets its own client
// and current-window selection; detaching returns to the picker.
func interact(p Pane) error {
	socket, err := tm("display-message", "-p", "#{socket_path}")
	if err != nil {
		return err
	}
	name := fmt.Sprintf("%s%d_%d", interactionPrefix, os.Getpid(), time.Now().UnixNano())
	id, err := tm("new-session", "-d", "-P", "-F", "#{session_id}", "-s", name, "-t", "="+p.Session)
	if err != nil {
		return err
	}
	defer tm("kill-session", "-t", id)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM)
	defer signal.Stop(signals)
	if _, err = tm("select-window", "-t", id+":"+p.Index); err != nil {
		return err
	}
	if _, err = tm("select-pane", "-t", p.ID); err != nil {
		return err
	}
	attach := exec.Command("tmux", "-S", socket, "attach-session", "-f", "ignore-size", "-t", id)
	attach.Stdin = os.Stdin
	attach.Stdout = os.Stdout
	attach.Stderr = os.Stderr
	for _, v := range os.Environ() {
		if !strings.HasPrefix(v, "TMUX=") && !strings.HasPrefix(v, "TMUX_PANE=") {
			attach.Env = append(attach.Env, v)
		}
	}
	if err = attach.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- attach.Wait() }()
	select {
	case err = <-done:
		return err
	case <-signals:
		tm("kill-session", "-t", id)
		os.Exit(1)
		return nil
	}
}
