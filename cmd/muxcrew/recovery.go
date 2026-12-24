package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const recoveryOption = "@muxcrew_resume"

// The first three fields locate a pane across a tmux restart. Pane IDs only
// identify a pane within one server lifetime.
type location struct{ Session, Index, Number string }
type savedAgent struct {
	location
	Window, Dir, Agent string
	Thread, StoreDir   string `json:",omitempty"`
}

type recoveryPane struct {
	location
	id, window, dir, command, marker string
	pid                              int
}

func recoveryLayout() ([]recoveryPane, error) {
	raw, err := tm("list-panes", "-a", "-F", "#{session_name}\t#{window_index}\t#{pane_index}\t#{pane_id}\t#{pane_pid}\t#{pane_current_command}\t#{@muxcrew_resume}\t#{pane_current_path}\t#{window_name}")
	if err != nil {
		return nil, err
	}
	var rows []recoveryPane
	for line := range strings.SplitSeq(raw, "\n") {
		f := strings.Split(line, "\t")
		if len(f) != 9 || strings.HasPrefix(f[0], interactionPrefix) {
			continue
		}
		pid, err := strconv.Atoi(f[4])
		if err != nil {
			continue
		}
		rows = append(rows, recoveryPane{location{f[0], f[1], f[2]}, f[3], f[8], f[7], f[5], f[6], pid})
	}
	return rows, nil
}

func (p recoveryPane) saved() (savedAgent, bool) {
	var a savedAgent
	ok := json.Unmarshal([]byte(p.marker), &a) == nil && validAgent(a) && a.Dir == p.dir
	return a, ok
}
func forgetSaved(p recoveryPane) {
	if p.marker != "" {
		_, _ = tm("set-option", "-pu", "-t", p.id, recoveryOption)
	}
}
func validAgent(a savedAgent) bool {
	return (a.Agent == "Codex" || a.Agent == "Claude") && (a.Thread == "" || threadUUID.MatchString(a.Thread))
}

// Resurrect ignores unknown row types. Keeping the metadata in its snapshot
// pairs the conversation with the exact layout selected by the user.
func checkpointAgents(path string) error {
	rows, err := inventory()
	if err != nil {
		return err
	}
	active := map[string]Pane{}
	for _, p := range rows {
		active[p.ID] = p
	}
	layout, err := recoveryLayout()
	if err != nil {
		return err
	}
	var extra strings.Builder
	for _, p := range layout {
		a, marked := p.saved()
		if live, ok := active[p.id]; ok {
			forgetSaved(p)
			a = savedAgent{Agent: live.Agent, Thread: live.Thread, StoreDir: live.StoreDir}
			if !threadUUID.MatchString(a.Thread) {
				a.Thread = titleThread(live.Agent, live.Title)
			}
		} else if !marked {
			continue
		}
		a.location, a.Window, a.Dir = p.location, p.window, p.dir
		b, err := json.Marshal(a)
		if err != nil {
			return err
		}
		fmt.Fprintf(&extra, "muxcrew\t%s\n", b)
	}
	if extra.Len() == 0 {
		return nil
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(extra.String())
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func titleThread(agent, title string) string {
	if agent == "Codex" {
		for word := range strings.FieldsSeq(title) {
			if threadUUID.MatchString(word) {
				return word
			}
		}
	}
	return ""
}

func lastSnapshot() (string, error) {
	dir, err := tm("show-options", "-gqv", "@resurrect-dir")
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	if dir == "" {
		dir = filepath.Join(home, ".tmux", "resurrect")
		if !exists(dir) {
			data := os.Getenv("XDG_DATA_HOME")
			if data == "" {
				data = filepath.Join(home, ".local", "share")
			}
			dir = filepath.Join(data, "tmux", "resurrect")
		}
	} else {
		host, _ := os.Hostname()
		dir = strings.NewReplacer("$HOME", home, "$HOSTNAME", host).Replace(dir)
		if dir == "~" || strings.HasPrefix(dir, "~/") {
			dir = filepath.Join(home, strings.TrimPrefix(dir, "~"))
		}
	}
	return filepath.Join(dir, "last"), nil
}

func restoredAgents(data string) map[location]savedAgent {
	names := map[[2]string]string{}
	rows := map[location]savedAgent{}
	for line := range strings.SplitSeq(data, "\n") {
		f := strings.Split(line, "\t")
		switch {
		case len(f) >= 4 && f[0] == "window":
			names[[2]string{f[1], f[2]}] = strings.TrimPrefix(f[3], ":")
		case len(f) >= 10 && f[0] == "pane":
			loc := location{f[1], f[2], f[5]}
			provider := agentName(f[9])
			rows[loc] = savedAgent{location: loc, Dir: strings.TrimPrefix(f[7], ":"), Agent: provider, Thread: titleThread(provider, f[6])}
		}
	}
	for loc, a := range rows {
		a.Window = names[[2]string{a.Session, a.Index}]
		rows[loc] = a
	}
	for line := range strings.SplitSeq(data, "\n") {
		raw, ok := strings.CutPrefix(line, "muxcrew\t")
		if !ok {
			continue
		}
		var a savedAgent
		if json.Unmarshal([]byte(raw), &a) == nil && validAgent(a) {
			p, exists := rows[a.location]
			if exists && a.Dir == p.Dir {
				rows[a.location] = a
			}
		}
	}
	return rows
}

// Resurrect leaves pre-existing panes alone when restoring into a running server.
func beforeRestore() error {
	ids, err := tm("list-panes", "-a", "-F", "#{pane_id}")
	if err != nil {
		return err
	}
	_, err = tm("set-option", "-g", "@muxcrew-before-restore", strings.Join(strings.Fields(ids), " "))
	return err
}

func markRestored() error {
	previous, err := tm("show-options", "-gqv", "@muxcrew-before-restore")
	if err != nil {
		return err
	}
	existing := map[string]bool{}
	for _, id := range strings.Fields(previous) {
		existing[id] = true
	}

	path, err := lastSnapshot()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	saved := restoredAgents(string(data))
	layout, err := recoveryLayout()
	if err != nil {
		return err
	}
	for _, p := range layout {
		a, ok := saved[p.location]
		if existing[p.id] || !ok || !validAgent(a) || p.dir != a.Dir {
			continue
		}
		raw, err := json.Marshal(a)
		if err != nil {
			return err
		}
		if _, err = tm("set-option", "-p", "-t", p.id, recoveryOption, string(raw)); err != nil {
			return err
		}
	}
	return nil
}
