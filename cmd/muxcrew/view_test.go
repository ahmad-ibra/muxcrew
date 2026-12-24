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
	for _, state := range []string{"Working", "Awaiting hook", "Ready", "Needs input", "Idle"} {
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
			if !strings.HasSuffix(strings.Join(strings.Fields(help.String()), " "), "q Close") {
				t.Fatalf("width %d (scrollback %v) help %q does not end with the Close action", width, snapshot != nil, help.String())
			}
		}
	}
}

type failingTerminal struct {
	tcell.Screen
	suspendErr, resumeErr error
	keys                  string
}

func (s failingTerminal) Suspend() error { return s.suspendErr }
func (s failingTerminal) Resume() error  { return s.resumeErr }
func (s failingTerminal) Init() error {
	if err := s.Screen.Init(); err != nil {
		return err
	}
	for _, r := range s.keys {
		s.Screen.(tcell.SimulationScreen).InjectKey(tcell.KeyRune, r, tcell.ModNone)
	}
	return nil
}

// Stand-in tmux and ps: one Codex pane, grouped-session setup and cleanup
// without a server or a terminal. MUXCREW_FAIL names a tmux command to fail.
func stubTmux(t *testing.T) (calls func() string) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "calls")
	t.Setenv("MUXCREW_CALLS", logPath)
	t.Setenv("MUXCREW_FAIL", "")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	const tmux = `#!/bin/sh
echo "$*" >> "$MUXCREW_CALLS"
if [ -n "$MUXCREW_FAIL" ]; then
  case "$*" in *"$MUXCREW_FAIL"*) exit 1 ;; esac
fi
case "$*" in
  *list-panes*) printf '%%1\t$1\tdev\t0\t0\t4242\tcodex\t\ttitle\t@1\tapi\n' ;;
  *new-session*) echo '$12' ;;
  *socket_path*) echo /tmp/test-socket ;;
esac
`
	for name, script := range map[string]string{"tmux": tmux, "ps": "#!/bin/sh\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(logPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	return func() string {
		b, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
}

func TestInteractReturnsTerminalFailure(t *testing.T) {
	broken := errors.New("terminal disconnected")
	for _, phase := range []string{"suspend", "resume"} {
		t.Run(phase, func(t *testing.T) {
			calls := stubTmux(t)
			base := tcell.NewSimulationScreen("UTF-8")
			if err := base.Init(); err != nil {
				t.Fatal(err)
			}
			defer base.Fini()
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
			if log := calls(); strings.Count(log, "kill-session -t $12") != 1 {
				t.Fatalf("grouped session cleanup: %s", log)
			}
		})
	}
}

// A picker cannot keep running on a terminal it failed to leave: pressing r
// must end the dashboard with the error, not carry on to the next key.
func TestDashboardExitsOnTerminalFailure(t *testing.T) {
	calls := stubTmux(t)
	broken := errors.New("terminal disconnected")
	original := newScreen
	defer func() { newScreen = original }()
	newScreen = func() (tcell.Screen, error) {
		return failingTerminal{Screen: tcell.NewSimulationScreen("UTF-8"), suspendErr: broken, keys: "rq"}, nil
	}
	if got := dashboard("client0"); !errors.Is(got, broken) {
		t.Fatalf("expected terminal error, got %v", got)
	}
	if log := calls(); strings.Count(log, "kill-session -t $12") != 1 {
		t.Fatalf("grouped session cleanup: %s", log)
	}
}

// Attach and setup failures leave a working terminal, so the picker keeps
// running and shows them.
func TestInteractKeepsTmuxFailureInPicker(t *testing.T) {
	for _, command := range []string{"attach-session", "select-window"} {
		t.Run(command, func(t *testing.T) {
			calls := stubTmux(t)
			t.Setenv("MUXCREW_FAIL", command)
			base := tcell.NewSimulationScreen("UTF-8")
			if err := base.Init(); err != nil {
				t.Fatal(err)
			}
			defer base.Fini()
			v := view{screen: base}
			if err := v.interact(Pane{Session: "dev", ID: "%1", Index: "0"}); err != nil {
				t.Fatalf("picker should keep running, got %v", err)
			}
			if !strings.Contains(v.message, "exit status 1") {
				t.Fatalf("picker message: %q", v.message)
			}
			if log := calls(); strings.Count(log, "kill-session -t $12") != 1 {
				t.Fatalf("grouped session cleanup: %s", log)
			}
		})
	}
}

func TestShortcutGuideIncludesActionsWithoutAnAgent(t *testing.T) {
	s := tcell.NewSimulationScreen("UTF-8")
	if err := s.Init(); err != nil {
		t.Fatal(err)
	}
	defer s.Fini()
	s.SetSize(80, 16)
	v := view{screen: s, nextKey: "n"}
	var guide strings.Builder
	for _, offset := range []int{0, 10, 20, 30, 40} {
		v.keysOffset = offset
		v.drawKeys()
		for y := 2; y < 14; y++ {
			for x := 0; x < 80; x++ {
				r, _, _, _ := s.GetContent(x, y)
				guide.WriteRune(r)
			}
			guide.WriteByte('\n')
		}
	}
	for _, label := range []string{"Prefix n", "Keep or release", "Snooze", "Review draft", "Activity since last visit", "Review saved agents", "F12", "while typing"} {
		if !strings.Contains(guide.String(), label) {
			t.Errorf("missing shortcut %q", label)
		}
	}
}

func TestShortcutGuideWrapsAtNarrowWidths(t *testing.T) {
	for _, width := range []int{16, 32} {
		s := tcell.NewSimulationScreen("UTF-8")
		if err := s.Init(); err != nil {
			t.Fatal(err)
		}
		s.SetSize(width, 12)
		v := view{screen: s, nextKey: "n"}
		var guide []string
		for offset := 0; offset < 400; offset += 8 {
			v.keysOffset = offset
			v.drawKeys()
			for y := 2; y < 10; y++ {
				var line strings.Builder
				for x := 0; x < width; x++ {
					r, _, _, _ := s.GetContent(x, y)
					line.WriteRune(r)
				}
				guide = append(guide, strings.TrimSpace(line.String()))
			}
		}
		s.Fini()
		text := strings.Join(strings.Fields(strings.Join(guide, " ")), " ")
		for _, want := range []string{"Prefix n", "←→ / Home/End", "hjkl / arrows", "Snooze a request for 10 / 30 minutes", "Open reviewed draft in composer", "Return after editing or sending in agent"} {
			if !strings.Contains(text, want) {
				t.Errorf("width %d: guide clips %q", width, want)
			}
		}
	}
}
