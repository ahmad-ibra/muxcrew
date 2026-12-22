package main

import (
	"errors"
	"os"
	"path/filepath"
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

type failingTerminal struct {
	tcell.Screen
	suspendErr, resumeErr error
}

func (s failingTerminal) Suspend() error { return s.suspendErr }
func (s failingTerminal) Resume() error  { return s.resumeErr }

func TestInteractReturnsTerminalFailure(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls")
	t.Setenv("MUXCREW_CALLS", logPath)
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	// Exercise grouped-session setup and cleanup without attaching to a terminal.
	const stub = `#!/bin/sh
echo "$*" >> "$MUXCREW_CALLS"
case "$*" in
  *new-session*) echo '$12' ;;
  *socket_path*) echo /tmp/test-socket ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "tmux"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"suspend", "resume"} {
		t.Run(phase, func(t *testing.T) {
			if err := os.WriteFile(logPath, nil, 0600); err != nil {
				t.Fatal(err)
			}
			base := tcell.NewSimulationScreen("UTF-8")
			if err := base.Init(); err != nil {
				t.Fatal(err)
			}
			defer base.Fini()
			broken := errors.New("terminal disconnected")
			screen := failingTerminal{Screen: base}
			if phase == "suspend" {
				screen.suspendErr = broken
			} else {
				screen.resumeErr = broken
			}
			v := view{screen: screen}
			if got := v.interact(Pane{Session: "dev", ID: "%1", Index: "0"}); !errors.Is(got, broken) {
				t.Fatalf("expected terminal error, got %v", got)
			}
			calls, err := os.ReadFile(logPath)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Count(string(calls), "kill-session -t $12") != 1 {
				t.Fatalf("grouped session cleanup: %s", calls)
			}
		})
	}
}
