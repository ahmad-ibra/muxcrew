package main

import (
	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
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
	if primary.key != "" {
		if x+primary.width()+1 > right {
			primary.label = ""
		}
		if x+primary.width() <= right {
			draw(x, primary, highlight)
			x += primary.width() + 2
		}
	}
	if withKeys {
		help := shortcut{"?", "Keys"}
		at := right - help.width() - 2
		if at >= x {
			draw(at, help, key)
			right = at - 1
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

// Keep direct actions visible and put the complete reference behind "?". The
// same shortcut definitions drive both, so key names stay consistent.
func (v *view) pickerActions() (shortcut, []shortcut) {
	if v.selected >= len(v.rows) {
		return shortcut{"S", "Resume agents"}, []shortcut{{"i", "Toggle inbox"}}
	}
	primary := shortcut{"Enter", "Jump"}
	actions := []shortcut{{"j/k", "Select"}, {"S", "Resume"}, {"r", "Interact"}, {"R", "Rename"}, {"Tab", "Scrollback"}, {"h/l", "Pan"}, {"0–9", "Jump to window"}}
	if v.previewLines != nil {
		primary = shortcut{"Tab", "Live view"}
		actions = []shortcut{{"hjkl", "Scroll"}, {"Enter", "Jump"}, {"r", "Interact"}, {"R", "Rename"}, {"S", "Resume"}, {"0–9", "Jump to window"}}
	}
	if v.rows[v.selected].State == "Needs input" {
		actions = append([]shortcut{{"s", "Snooze"}}, actions...)
	}
	p := v.rows[v.selected]
	if p.State == "Ready" {
		label := "Keep for later"
		if p.Kept {
			label = "Remove from inbox"
		}
		actions = append([]shortcut{{"K", label}, {"x", "Dismiss reply"}}, actions...)
	}
	if p.Draft != "" && (p.State == "Ready" || p.State == "Idle") {
		actions = append([]shortcut{{"D", "Send draft"}}, actions...)
	}
	actions = append(actions, shortcut{"i", "Toggle inbox"}, shortcut{"H", "Since last visit"}, shortcut{"d", "Edit next task"})
	return primary, actions
}

func (v *view) pickerFooter(now int64) {
	w, h := v.screen.Size()
	if v.snoozeTarget != nil {
		v.line(1, h-2, w, "Snooze "+v.snoozeTarget.Window, footerText)
		v.actionBar(shortcut{"1", "10 min"}, shortcut{"Esc", "Cancel"}, false, shortcut{"2", "30 min"})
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
	// Keep the footer quiet even on an ultrawide display.
	visible := actions[:min(3, len(actions))]

	v.actionBar(primary, shortcut{"q", "Close"}, len(actions) > 0, visible...)
}

func (v *view) drawKeys() {
	s := v.screen
	w, h := s.Size()
	s.Clear()
	v.line(1, 0, w, "Picker shortcuts", pickerAccent.Bold(true))
	primary, actions := v.pickerActions()
	rows := append([]shortcut{primary}, actions...)
	rows = append(rows, shortcut{"q / Esc", "Close picker"})
	visible := max(1, h-4)
	v.keysOffset = min(v.keysOffset, max(0, len(rows)-visible))
	for i, row := range rows[v.keysOffset:] {
		if i >= visible {
			break
		}
		v.line(2, i+2, 10, row.key, pickerAccent.Bold(true))
		v.line(12, i+2, w, row.label, tcell.StyleDefault)
	}
	var hints []shortcut
	if len(rows) > visible {
		hints = []shortcut{{"j/k", "Scroll"}}
	}
	v.actionBar(shortcut{}, shortcut{"Esc", "Back"}, false, hints...)
	s.HideCursor()
	s.Show()
}
