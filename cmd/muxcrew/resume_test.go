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

func TestShellStatusProtectsJobsOnThePaneTerminal(t *testing.T) {
	// ps reports tpgid per controlling terminal: every process on the pane's
	// terminal shares the shell's value, and job control gives each job its
	// own process group.
	shell := process{pid: 10, group: 10, fg: 10, name: "-zsh"}
	for _, tc := range []struct {
		name     string
		command  string
		shell    process
		children []process
		want     string
	}{
		{"prompt", "zsh", shell, nil, resumeReady},
		{"background or stopped job", "zsh", shell, []process{{pid: 30, group: 30, fg: 10, name: "vim"}}, resumeJobs},
		{"helper on its own terminal", "zsh", shell, []process{{pid: 40, group: 40, fg: 40, name: "zsh"}}, resumeReady},
		{"helper without a terminal", "zsh", shell, []process{{pid: 50, group: 50, fg: 0, name: "gitstatusd"}}, resumeReady},
		{"foreground command", "sleep", process{pid: 10, group: 10, fg: 60, name: "-zsh"}, []process{{pid: 60, group: 60, fg: 60, name: "sleep"}}, resumeBusy},
	} {
		tree := map[int][]process{1: {tc.shell}, 10: tc.children}
		if got := shellStatus(recoveryPane{command: tc.command, pid: 10}, tree); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}
