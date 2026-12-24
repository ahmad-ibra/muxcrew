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
	if edit.result != nil {
		v.line(1, h-2, w, "Saving window and "+edit.target.Agent+" session name…", style)
		v.actionBar(shortcut{}, shortcut{}, false)
		v.showProgress("Renaming to "+string(edit.name), edit.frame)
		return
	}
	left := edit.name[:edit.cursor]
	skip := 0
	col := len(label) + 1 + runewidth.StringWidth(string(left))
	for col >= w && skip < len(left) {
		col -= runewidth.RuneWidth(left[skip])
		skip++
	}
	v.line(1, h-2, w, label+string(edit.name[skip:]), style)
	if v.message != "" {
		v.line(1, h-3, w, v.message, tcell.StyleDefault.Foreground(tcell.NewHexColor(0xffcb75)))
	}
	v.actionBar(shortcut{"Enter", "Save name"}, shortcut{"Esc", "Cancel"}, false, shortcut{"Ctrl-u", "Clear"})
	if col < w && h >= 2 {
		v.screen.ShowCursor(col, h-2)
	}
}
