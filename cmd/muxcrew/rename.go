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
	result <-chan string // Non-nil while the submitted rename is running.
	frame  int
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
		result := make(chan string, 1)
		edit.result = result
		edit.name = []rune(name)
		target := edit.target
		go func() { result <- renameSelection(target, name) }()
	default:
		edit.name, edit.cursor = editText(edit.name, edit.cursor, e)
	}
}

func editText(text []rune, cursor int, e *tcell.EventKey) ([]rune, int) {
	switch e.Key() {
	case tcell.KeyLeft:
		cursor = max(0, cursor-1)
	case tcell.KeyRight:
		cursor = min(len(text), cursor+1)
	case tcell.KeyHome, tcell.KeyCtrlA:
		cursor = 0
	case tcell.KeyEnd, tcell.KeyCtrlE:
		cursor = len(text)
	case tcell.KeyCtrlU:
		text = nil
		cursor = 0
	case tcell.KeyBackspace, tcell.KeyBackspace2:
		if cursor > 0 {
			cursor--
			text = append(text[:cursor], text[cursor+1:]...)
		}
	case tcell.KeyDelete:
		if cursor < len(text) {
			text = append(text[:cursor], text[cursor+1:]...)
		}
	case tcell.KeyRune:
		if r := e.Rune(); !unicode.IsControl(r) {
			text = append(text, 0)
			copy(text[cursor+1:], text[cursor:])
			text[cursor] = r
			cursor++
		}
	}
	return text, cursor
}

func (v *view) drawRename(w, h int, style tcell.Style) {
	const label = "Rename: "
	edit := v.rename
	if edit.result != nil {
		v.line(1, h-2, w, "Saving window and "+edit.target.Agent+" session name…", style)
		v.actionBar(shortcut{}, shortcut{}, false)
		v.showProgress("Renaming to "+string(edit.name), edit.frame)
		return
	}
	v.drawText(1, h-2, w, label, edit.name, edit.cursor, style)
	if v.message != "" {
		v.line(1, h-3, w, v.message, tcell.StyleDefault.Foreground(tcell.NewHexColor(0xffcb75)))
	}
	v.actionBar(shortcut{"Enter", "Save name"}, shortcut{"Esc", "Cancel"}, false, shortcut{"Ctrl-u", "Clear"})
}

func (v *view) drawText(x, y, w int, label string, text []rune, cursor int, style tcell.Style) {
	left := text[:cursor]
	skip := 0
	col := len(label) + x + runewidth.StringWidth(string(left))
	for col >= w && skip < len(left) {
		col -= runewidth.RuneWidth(left[skip])
		skip++
	}
	v.line(x, y, w, label+string(text[skip:]), style)
	if col < w && y >= 0 {
		v.screen.ShowCursor(col, y)
	}
}
