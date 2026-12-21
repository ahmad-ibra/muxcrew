package main

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestPickerStatusColors(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	screen.SetSize(66, 24)
	v := view{screen: screen, previewLines: []previewLine{}}
	for _, state := range []string{"Working", "Tracking", "Finished", "Needs input", "Idle"} {
		v.rows = append(v.rows, Pane{attention: attention{State: state}})
	}
	colors := map[tcell.Color]string{}
	for i, p := range v.rows {
		v.selected = i
		v.draw()
		r, _, style, _ := screen.GetContent(41, 3+i)
		fg, selectedBG, _ := style.Decompose()
		if r != rune(p.State[0]) || fg == tcell.ColorDefault || selectedBG == tcell.ColorDefault {
			t.Fatalf("selected status %s is missing its label or highlight", p.State)
		}
		if other, exists := colors[fg]; exists {
			t.Fatalf("%s and %s share a foreground color", p.State, other)
		}
		colors[fg] = p.State
		v.selected = (i + 1) % len(v.rows)
		v.draw()
		_, _, style, _ = screen.GetContent(41, 3+i)
		if normalFG, normalBG, _ := style.Decompose(); normalFG != fg || normalBG == selectedBG {
			t.Fatalf("selection changed the status color or failed to highlight %s", p.State)
		}
	}
}

func TestHelpKeepsExitHintOnNarrowPopups(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	for _, snapshot := range [][]previewLine{nil, {}} {
		for _, width := range []int{120, 81, 66, 40, 20} {
			screen.SetSize(width, 24)
			v := view{screen: screen, previewLines: snapshot}
			v.draw()
			var help strings.Builder
			for x := 0; x < width; x++ {
				r, _, _, _ := screen.GetContent(x, 23)
				help.WriteRune(r)
			}
			if !strings.HasSuffix(strings.TrimSpace(help.String()), "q close") {
				t.Fatalf("width %d (scrollback %v) help %q does not end with the exit hint", width, snapshot != nil, help.String())
			}
		}
	}
}
