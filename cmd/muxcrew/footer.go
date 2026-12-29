package main

import (
	"fmt"
	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
	"strings"
)

// The primary action sits at the leading edge. Secondary actions are shown
// only when their complete key and label fit before the trailing exit hint.
type shortcut struct{ key, label string }

func (s shortcut) width() int {
	width := runewidth.StringWidth(s.key) + 2
	if s.label != "" {
		width += 1 + runewidth.StringWidth(s.label)
	}
	return width
}

var footerText = tcell.StyleDefault.Foreground(tcell.NewHexColor(0x9ca9ba))

func (v *view) actionBar(primary, exit shortcut, withKeys bool, secondary ...shortcut) {
	w, h := v.screen.Size()
	if w < 1 || h < 1 {
		return
	}
	bar := tcell.StyleDefault.Background(tcell.NewHexColor(0x263142)).Foreground(tcell.NewHexColor(0xdbe1ec))
	key := bar.Background(tcell.NewHexColor(0x3c4b5c)).Bold(true)
	highlight := bar.Background(tcell.NewHexColor(0x76d6d2)).Foreground(tcell.NewHexColor(0x18282d)).Bold(true)
	for x := 0; x < w; x++ {
		v.screen.SetContent(x, h-1, ' ', nil, bar)
	}
	draw := func(x int, s shortcut, style tcell.Style) {
		v.line(x, h-1, w, " "+s.key+" ", style)
		v.line(x+runewidth.StringWidth(s.key)+3, h-1, w, s.label, bar)
	}
	if w < exit.width()+2 || (primary.key != "" && w < exit.width()+len(primary.key)+7) {
		exit.label = ""
	}
	right := max(0, w-1-exit.width())
	if exit.key != "" {
		draw(right, exit, key)
	}
	x := 1
	if withKeys {
		help := shortcut{"?", "All keys"}
		if v.rename != nil || v.inbox != nil && v.inbox.mode == "draft" {
			help.key = "F1"
		}
		if right-help.width()-2 < x+primary.width()+1 {
			help.label = ""
		}
		at := right - help.width() - 2
		if at >= x+len(primary.key)+3 {
			draw(at, help, key)
			right = at - 1
		}
	}
	if primary.key != "" {
		if x+primary.width() > right {
			primary.label = ""
		}
		if x+primary.width() <= right {
			draw(x, primary, highlight)
			x += primary.width() + 2
		}
	}
	secondaryKey := bar.Foreground(tcell.NewHexColor(0xb5d7de)).Bold(true)
	for _, s := range secondary {
		if x+s.width()+1 <= right {
			draw(x, s, secondaryKey)
			x += s.width() + 2
		}
	}
}

// Reserve the footer for navigation and the selected agent's most likely next action.
func (v *view) pickerActions() (shortcut, []shortcut) {
	inbox := shortcut{"i", "Inbox"}
	if v.onlyInbox {
		inbox.label = "All agents"
	}
	if v.selected >= len(v.rows) {
		return shortcut{"S", "Resume agents"}, []shortcut{inbox, {"u", "Usage"}}
	}
	if v.previewLines != nil {
		return shortcut{"Tab", "Live view"}, []shortcut{{"hjkl", "Scroll"}, {"Enter", "Jump"}}
	}
	p := v.rows[v.selected]
	action := shortcut{"d", "Draft task"}
	switch {
	case p.State == "Needs input":
		action = shortcut{"s", "Snooze"}
	case p.Draft != "" && (p.State == "Ready" || p.State == "Idle"):
		action = shortcut{"D", "Review draft"}
	case p.State == "Ready" && p.Kept:
		action = shortcut{"x", "Dismiss"}
	case p.State == "Ready":
		action = shortcut{"K", "Keep reply"}
	}
	return shortcut{"Enter", "Jump"}, []shortcut{action, inbox, {"u", "Usage"}, {"j/k", "Select"}}
}

func (v *view) pickerFooter(now int64) {
	w, h := v.screen.Size()
	if v.snoozeTarget != nil {
		v.line(1, h-2, w, "Snooze "+v.snoozeTarget.Window, footerText)
		v.actionBar(shortcut{"1", "10 min"}, shortcut{"Esc", "Cancel"}, true, shortcut{"2", "30 min"})
		return
	}
	if v.message != "" {
		v.line(1, h-2, w, v.message, tcell.StyleDefault.Foreground(tcell.NewHexColor(0xffcb75)))
	} else if v.selected < len(v.rows) {
		p := v.rows[v.selected]
		detail := p.context(now)
		if p.Draft != "" {
			detail = "Next task · " + p.Draft
		}
		v.line(1, h-2, w, detail, footerText)
	}
	primary, actions := v.pickerActions()
	v.actionBar(primary, shortcut{"q", "Close"}, true, actions...)
}

func (v *view) drawKeys() {
	s := v.screen
	w, h := s.Size()
	s.Clear()
	next := v.nextKey
	if next == "" {
		next = "a"
	}
	rows := []shortcut{
		{"", "tmux shortcuts"},
		{"Prefix g", "Open MuxCrew"}, {"Prefix " + next, "Next agent in inbox"},
		{"", "Navigate"},
		{"Enter", "Jump to the selected agent"}, {"j/k or ↑↓", "Select agent"}, {"0–9", "Jump by window number"},
		{"r / F12", "Interact / return from agent"}, {"q / Esc", "Close picker or return"},
		{"", "Inbox"},
		{"i", "Inbox / all agents"}, {"K", "Keep or release a ready reply"}, {"x", "Dismiss a ready reply"},
		{"s → 1/2", "Snooze a request for 10 / 30 minutes"},
		{"", "Tasks and activity"},
		{"u", "Provider token usage, spend and limits · r refreshes"},
		{"d", "Edit next task · Enter saves"}, {"D", "Review draft when ready or idle"},
		{"Enter", "Open reviewed draft in composer"}, {"F12", "Return after editing or sending in agent"},
		{"H", "Activity since last visit"}, {"j/k or ↑↓", "Scroll activity or draft review"},
		{"", "Panes and sessions"},
		{"Tab", "Scrollback / live preview"}, {"hjkl / arrows", "Scroll in scrollback"}, {"h/l or ←→", "Pan live preview"},
		{"R", "Rename window and conversation"}, {"S", "Review saved agents · Enter resumes"},
		{"", "Editing and help"},
		{"←→ / Home/End", "Move cursor in draft or name"}, {"Ctrl-a/e", "Start / end of line"},
		{"⌫ / Delete", "Erase previous / next character"}, {"Ctrl-u", "Clear text"}, {"Esc", "Cancel editor"},
		{"? / F1", "All keys · use F1 while typing"},
	}
	const keyEnd = 16
	stacked := false
	for _, row := range rows {
		stacked = stacked || keyEnd+1+runewidth.StringWidth(row.label) > w
	}
	type guideLine struct {
		key, label string
		x          int
	}
	var lines []guideLine
	for _, row := range rows {
		switch {
		case row.key == "":
			lines = append(lines, guideLine{"", row.label, 1})
		case stacked:
			lines = append(lines, guideLine{key: row.key})
			for _, text := range wrapText(row.label, max(1, w-4)) {
				lines = append(lines, guideLine{"", text, 4})
			}
		default:
			lines = append(lines, guideLine{row.key, row.label, keyEnd + 1})
		}
	}
	visible := max(1, h-4)
	v.keysOffset = min(v.keysOffset, max(0, len(lines)-visible))
	v.line(1, 0, w, "All shortcuts", pickerAccent.Bold(true))
	rangeLabel := fmt.Sprintf("%d–%d / %d", v.keysOffset+1, min(len(lines), v.keysOffset+visible), len(lines))
	if w > 32 {
		v.line(w-runewidth.StringWidth(rangeLabel)-1, 0, w, rangeLabel, footerText)
	}
	for i, line := range lines[v.keysOffset:min(len(lines), v.keysOffset+visible)] {
		style := footerText
		if line.x == 1 {
			style = pickerAccent.Bold(true)
		}
		v.line(2, i+2, w, line.key, tcell.StyleDefault.Bold(true))
		v.line(line.x, i+2, w, line.label, style)
	}
	var hints []shortcut
	if len(lines) > visible {
		hints = []shortcut{{"j/k", "Scroll"}}
	}
	v.actionBar(shortcut{}, shortcut{"Esc", "Back"}, false, hints...)
	s.HideCursor()
	s.Show()
}

func wrapText(s string, width int) []string {
	var lines []string
	line := ""
	for _, word := range strings.Fields(s) {
		if line != "" && runewidth.StringWidth(line+" "+word) > width {
			lines, line = append(lines, line), ""
		}
		if line != "" {
			line += " "
		}
		line += word
	}
	return append(lines, line)
}
