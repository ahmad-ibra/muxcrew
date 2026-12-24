package main

import (
	"errors"
	"fmt"
	"github.com/mattn/go-runewidth"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v2"
)

const draftLimit = 600

type inboxDialog struct {
	target         Pane
	mode           string
	text           []rune
	cursor, offset int
}

func (v *view) openInbox(mode string, p Pane) {
	v.message = ""
	v.inbox = &inboxDialog{target: p, mode: mode, text: []rune(p.Draft), cursor: utf8.RuneCountInString(p.Draft)}
}

func (v *view) drawInbox() {
	d := v.inbox
	w, h := v.screen.Size()
	v.screen.Clear()
	v.screen.HideCursor()
	v.line(1, 0, w, d.target.Window+" · "+d.target.Agent, pickerAccent.Bold(true))
	switch d.mode {
	case "history":
		v.line(1, 2, w, "Since last visit", pickerAccent.Bold(true))
		now := time.Now().UnixNano()
		var lines []string
		showEarlier := false
		for i := len(d.target.History) - 1; i >= 0; i-- {
			item := d.target.History[i]
			if item.At <= d.target.Visited && !showEarlier {
				if len(lines) == 0 {
					lines = append(lines, "No new activity")
				}
				lines = append(lines, "Earlier")
				showEarlier = true
			}
			lines = append(lines, relativeTime(item.At, now)+"  "+item.Text)
		}
		if len(lines) == 0 {
			lines = append(lines, "No recorded activity yet")
		}
		height := max(1, h-5)
		d.offset = min(d.offset, max(0, len(lines)-height))
		for i, line := range lines[d.offset:] {
			if i >= height {
				break
			}
			v.line(1, 3+i, w, line, tcell.StyleDefault)
		}
		v.actionBar(shortcut{}, shortcut{"Esc", "Back"}, false, shortcut{"j/k", "Scroll"})
	case "draft":
		v.line(1, 2, w, "Next task", pickerAccent.Bold(true))
		v.drawText(1, 4, w, "", d.text, d.cursor, tcell.StyleDefault)
		v.actionBar(shortcut{"Enter", "Save draft"}, shortcut{"Esc", "Cancel"}, false, shortcut{"Ctrl-u", "Clear"})
	case "send":
		v.line(1, 2, w, "Review task in "+d.target.Window+"?", pickerAccent.Bold(true))
		lines := strings.Split(runewidth.Wrap(string(d.text), max(2, w-2)), "\n")
		height := max(1, h-6)
		d.offset = min(d.offset, max(0, len(lines)-height))
		for i, line := range lines[d.offset:] {
			if i >= height {
				break
			}
			v.line(1, 4+i, w, line, tcell.StyleDefault)
		}
		v.actionBar(shortcut{"Enter", "Open composer"}, shortcut{"Esc", "Cancel"}, false, shortcut{"j/k", "Scroll"})
	}
	v.line(1, h-2, w, v.message, footerText)
	v.screen.Show()
}

func (v *view) inboxKey(e *tcell.EventKey) {
	d := v.inbox
	if e.Key() == tcell.KeyEscape || e.Key() == tcell.KeyCtrlC || d.mode == "history" && e.Rune() == 'q' {
		v.inbox = nil
		v.message = ""
		return
	}
	switch d.mode {
	case "history", "send":
		if d.mode == "send" && e.Key() == tcell.KeyEnter {
			break
		}
		switch {
		case e.Key() == tcell.KeyDown || e.Rune() == 'j':
			d.offset++
		case e.Key() == tcell.KeyUp || e.Rune() == 'k':
			d.offset = max(0, d.offset-1)
		}
		return
	case "draft":
		if e.Key() != tcell.KeyEnter {
			if e.Key() == tcell.KeyRune && len(d.text) >= draftLimit {
				v.message = "Draft limit is 600 characters"
				return
			}
			d.text, d.cursor = editText(d.text, d.cursor, e)
			return
		}
	}
	if d.mode == "send" {
		v.inbox = nil
		if err := v.openInteraction(d.target, true); err != nil {
			v.message = err.Error()
		}
		v.resetPreview()
		v.refresh()
		return
	}
	v.inboxAction(d.target, d.mode, strings.TrimSpace(string(d.text)))
}
func (v *view) inboxAction(target Pane, action, text string) {
	var msg string
	var err error
	v.wait("Updating "+target.Window, func() { msg, err = updateInbox(target, action, text) })
	v.inbox = nil
	v.refresh()
	v.message = msg
	if err != nil {
		v.message = err.Error()
	}
}

func updateInbox(target Pane, action, text string) (string, error) {
	s, err := localServer()
	if err != nil {
		return "", err
	}
	var message string
	err = s.locked(func(rows []Pane) error {
		for _, p := range rows {
			if p.ID != target.ID || p.PID != target.PID || p.Thread != target.Thread || p.Agent != target.Agent {
				continue
			}
			switch action {
			case "dismiss":
				if p.State != "Ready" || p.Since != target.Since {
					return errors.New("Only the selected reply can be dismissed; snooze an input request with s")
				}
				p.Seen, p.Kept = true, false
				message = "Reply dismissed"
			case "keep":
				if p.State != "Ready" || p.Since != target.Since || p.Kept != target.Kept {
					return errors.New("Reply changed; reopen the picker action")
				}
				p.Kept = !p.Kept
				p.Seen = true
				message = "Removed from inbox"
				if p.Kept {
					message = "Kept for later"
				}
			case "draft", "stage":
				if p.Draft != target.Draft {
					return errors.New("Draft changed; reopen it to see the latest text")
				}
				if action == "draft" {
					if utf8.RuneCountInString(text) > draftLimit || clean(text) != text {
						return errors.New("Use one line of up to 600 characters")
					}
					p.Draft = text
					message = "Draft saved"
					if text == "" {
						message = "Draft cleared"
					}
					break
				}
				if p.Draft == "" || (p.State != "Ready" && p.State != "Idle") || p.Since != target.Since {
					return errors.New("Agent or turn changed; review the draft when the agent is ready")
				}
				// Consume before delivery. A failed or ambiguous submit must never auto-retry.
				draft := p.Draft
				p.Draft = ""
				if err := s.save(p.ID, p.attention); err != nil {
					return err
				}
				delivered, sendErr := s.stageDraft(p, draft)
				if !delivered {
					p.Draft = draft
					if err := s.save(p.ID, p.attention); err != nil {
						return err
					}
				}
				if sendErr != nil {
					return sendErr
				}
				message = "Draft moved to " + p.Window
				return nil
			default:
				return errors.New("Unknown inbox action")
			}
			return s.save(p.ID, p.attention)
		}
		return errors.New("The selected agent changed; reopen the picker action")
	})
	if err == nil {
		s.refresh()
	}
	return message, err
}

// Keep draft bytes outside tmux's command parser. Check foreground and copy mode again
// inside the tmux queue before inserting into the live composer. The user submits from the actual agent.
func (s server) stageDraft(p Pane, text string) (bool, error) {
	command, err := s.run("display-message", "-p", "-t", p.ID, "#{pane_current_command}")
	if err != nil {
		return false, err
	}
	if agentName(command) != p.Agent || strings.Contains(command, "/") {
		return false, errors.New("Agent is not in the foreground; draft retained")
	}
	buffer := fmt.Sprintf("muxcrew-draft-%d-%d", os.Getpid(), time.Now().UnixNano())
	if _, err = s.run("set-buffer", "-b", buffer, "--", text); err != nil {
		return false, err
	}
	defer s.run("delete-buffer", "-b", buffer)
	guard := "#{&&:#{==:#{pane_in_mode},0},#{==:#{pane_current_command}," + command + "}}"
	out, err := s.run("if-shell", "-F", "-t", p.ID, guard,
		"paste-buffer -p -t "+p.ID+" -b "+buffer+" ; display-message -p staged",
		"display-message -p busy")
	if err != nil {
		return true, errors.New("Delivery uncertain; check the agent pane before sending again")
	}
	if out != "staged" {
		return false, errors.New("Pane is busy; draft retained")
	}
	return true, nil
}
