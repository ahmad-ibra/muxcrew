package main

import (
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestPreviewColorsAndClipping(t *testing.T) {
	lines := previewRows("\x1b[1;31mred\nnext\x1b[0;38;2;12;34;56;48;5;123m界e\u0301\x1b[0mZ\x1b]0;hidden title\x07\n")
	if len(lines) != 2 || lines[1].width != 8 {
		t.Fatalf("unexpected dimensions: %+v", lines)
	}
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	lines[1].draw(s, 0, 0, 8, 0)
	_, _, st, _ := s.GetContent(0, 0)
	fg, _, attr := st.Decompose()
	if fg != tcell.PaletteColor(1) || attr&tcell.AttrBold == 0 {
		t.Fatal("preceding line's red bold style was lost")
	}
	lines[1].draw(s, 0, 1, 8, 5)
	wide, _, _, _ := s.GetContent(0, 1)
	r, combining, st, _ := s.GetContent(1, 1)
	fg, bg, _ := st.Decompose()
	if wide != ' ' || r != 'e' || string(combining) != "\u0301" || fg != tcell.NewRGBColor(12, 34, 56) || bg != tcell.PaletteColor(123) {
		t.Fatalf("clipped row: first %q, second %q%q %v/%v", wide, r, string(combining), fg, bg)
	}
	if r, _, st, _ := s.GetContent(2, 1); r != 'Z' || st != tcell.StyleDefault {
		t.Fatal("reset did not restore default style")
	}
}
