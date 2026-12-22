package main

import (
	"strings"
	"unicode"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// Remember the selected pane while the picker refreshes. Names and indexes can
// change, and the pane can move or switch conversations before the user
// presses Enter.
type renameEditor struct {
	target Pane
	name   []rune
	cursor int
}

func (v *view) editName(e *tcell.EventKey) {
	edit := v.rename
	switch e.Key() {
	case tcell.KeyEscape, tcell.KeyCtrlC:
		v.rename = nil
		v.message = ""
	case tcell.KeyEnter:
		name := strings.TrimSpace(string(edit.name))
		if name == "" {
			v.message = "Enter a window name"
			return
		}
		v.message = renameSelection(edit.target, name)
		v.rename = nil
		v.refresh()
	case tcell.KeyLeft:
		edit.cursor = max(0, edit.cursor-1)
	case tcell.KeyRight:
		edit.cursor = min(len(edit.name), edit.cursor+1)
	case tcell.KeyHome, tcell.KeyCtrlA:
		edit.cursor = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		edit.cursor = len(edit.name)
	case tcell.KeyCtrlU:
		edit.name = nil
		edit.cursor = 0
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if edit.cursor > 0 {
			edit.cursor--
			edit.name = append(edit.name[:edit.cursor], edit.name[edit.cursor+1:]...)
		}
	case tcell.KeyDelete:
		if edit.cursor < len(edit.name) {
			edit.name = append(edit.name[:edit.cursor], edit.name[edit.cursor+1:]...)
		}
	case tcell.KeyRune:
		if r := e.Rune(); !unicode.IsControl(r) {
			edit.name = append(edit.name, 0)
			copy(edit.name[edit.cursor+1:], edit.name[edit.cursor:])
			edit.name[edit.cursor] = r
			edit.cursor++
		}
	}
}

func (v *view) drawRename(w, h int, style tcell.Style) {
	const label = "Rename: "
	edit := v.rename
	left := edit.name[:edit.cursor]
	skip := 0
	col := len(label) + 1 + runewidth.StringWidth(string(left))
	for col >= w && skip < len(left) {
		col -= runewidth.RuneWidth(left[skip])
		skip++
	}
	v.line(1, h-2, w, label+string(edit.name[skip:]), style)
	hint := "Enter rename window + session  Esc cancel  Ctrl-u clear"
	if v.message != "" {
		hint = v.message + " · " + hint
	}
	v.line(1, h-1, w, hint, style)
	if col < w && h >= 2 {
		v.screen.ShowCursor(col, h-2)
	}
}
