package main

import (
	"strings"
	"testing"

	"github.com/gdamore/tcell/v2"
)

func TestResumeFooterFitsAvailableActions(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	v := view{screen: screen, resume: &resumeDialog{}}
	for _, tc := range []struct {
		width, rows int
		want        []string
		absent      []string
	}{
		{88, 3, []string{"Enter", "Resume agents", "Esc", "Back"}, []string{"Scroll"}},
		{88, 20, []string{"Enter", "Resume agents", "j/k", "Scroll", "Esc", "Back"}, nil},
		{32, 20, []string{"Enter", "Resume", "Esc", "Back"}, []string{"Scro"}},
		{16, 1, []string{"Enter", "Esc"}, []string{"Resu", "Bac"}},
		{32, 0, []string{"Esc", "Back"}, []string{"Enter", "Scroll"}},
	} {
		screen.SetSize(tc.width, 12)
		v.resume.rows = make([]resumeRow, tc.rows)
		for i := range v.resume.rows {
			v.resume.rows[i].status = resumeReady
		}
		v.drawResume()
		var line strings.Builder
		for x := 0; x < tc.width; x++ {
			r, _, _, _ := screen.GetContent(x, 11)
			line.WriteRune(r)
		}
		for _, s := range tc.want {
			if !strings.Contains(line.String(), s) {
				t.Fatalf("%dx12, %d rows: missing %q in %q", tc.width, tc.rows, s, line.String())
			}
		}
		for _, s := range tc.absent {
			if strings.Contains(line.String(), s) {
				t.Fatalf("%dx12, %d rows: unexpected %q in %q", tc.width, tc.rows, s, line.String())
			}
		}
	}
}
