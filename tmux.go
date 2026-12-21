package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type Pane struct {
	ID, Session, Index, Number, Window, Agent, State string
	PID                                              int
	Observed                                         string
}

func (p Pane) Target() string { return p.Session + ":" + p.Index + "." + p.Number }
func cmd(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, name, args...).Output()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", name, args[0], err)
	}
	return strings.TrimSuffix(string(b), "\n"), nil
}
func tm(args ...string) (string, error) { return cmd("tmux", args...) }
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
func agentName(name string) string {
	switch filepath.Base(name) {
	case "codex", "codex-cli":
		return "Codex"
	case "claude", "claude-code":
		return "Claude"
	}
	return ""
}

type process struct {
	pid, group, fg int
	name           string
}

func processTree() (map[int][]process, error) {
	data, err := cmd("ps", "-axo", "pid=,ppid=,pgid=,tpgid=,comm=")
	if err != nil {
		return nil, err
	}
	tree := map[int][]process{}
	for _, line := range strings.Split(data, "\n") {
		f := strings.Fields(line)
		if len(f) < 5 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		parent, _ := strconv.Atoi(f[1])
		group, _ := strconv.Atoi(f[2])
		fg, _ := strconv.Atoi(f[3])
		tree[parent] = append(tree[parent], process{pid, group, fg, strings.Join(f[4:], " ")})
	}
	return tree, nil
}
func foreground(tree map[int][]process, root int) (string, int) {
	queue := []int{root}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, child := range tree[p] {
			if a := agentName(child.name); a != "" && child.group == child.fg {
				return a, child.pid
			}
			queue = append(queue, child.pid)
		}
	}
	return "", 0
}

const paneFormat = "#{pane_id}\t#{session_id}\t#{session_name}\t#{window_index}\t#{pane_index}\t#{pane_pid}\t#{pane_current_command}\t#{@muxcrew_hook}\t#{@muxcrew_seen}\t#{window_name}"

func inventory() ([]Pane, error) {
	data, err := tm("list-panes", "-a", "-F", paneFormat)
	if err != nil {
		return nil, err
	}
	tree, err := processTree()
	if err != nil {
		return nil, err
	}
	rows := []Pane{}
	seen := map[string]bool{}
	for _, line := range strings.Split(data, "\n") {
		f := strings.SplitN(line, "\t", 10)
		if len(f) != 10 || strings.HasPrefix(f[2], interactionPrefix) || seen[f[0]] {
			continue
		}
		root, _ := strconv.Atoi(f[5])
		a, pid := foreground(tree, root)
		if a == "" {
			a = agentName(f[6])
			pid = root
		}
		if a == "" {
			continue
		}
		seen[f[0]] = true
		state := "Tracking"
		h := strings.Split(f[7], ":")
		if len(h) == 3 && h[0] == a && h[1] == strconv.Itoa(pid) {
			state = h[2]
		}
		observed, _ := strings.CutPrefix(f[8], strconv.Itoa(pid)+":")
		if observed == f[8] {
			observed = ""
		}
		rows = append(rows, Pane{Observed: observed, ID: f[0], Session: f[2], Index: f[3], Number: f[4], Window: clean(f[9]), Agent: a, State: state, PID: pid})
	}
	sort.SliceStable(rows, func(i, j int) bool { return rank(rows[i].State) < rank(rows[j].State) })
	return rows, nil
}
func rank(s string) int {
	switch s {
	case "Needs input":
		return 0
	case "Finished":
		return 1
	case "Working":
		return 2
	}
	return 3
}
func preview(id string) (string, error) { return tm("capture-pane", "-p", "-t", id) }
func screenState(screen string) string {
	lines := strings.Split(strings.TrimSpace(strings.ToLower(screen)), "\n")
	if len(lines) > 16 {
		lines = lines[len(lines)-16:]
	}
	tail := strings.Join(lines, "\n")
	// Prefer active controls near the bottom of the TUI over older output.
	for i := len(lines) - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if strings.Contains(s, "esc to interrupt") || strings.Contains(s, "esc to cancel") && strings.Contains(s, "working") {
			return "Working"
		}
		if strings.Contains(s, "esc to cancel") && (strings.Contains(tail, "would you like") || strings.Contains(tail, "do you want") || strings.Contains(tail, "enter to select")) {
			return "Needs input"
		}
		if strings.HasPrefix(s, "❯ 1.") || strings.HasPrefix(s, "› 1.") || strings.Contains(s, "tab to add notes") || strings.Contains(s, "enter to submit") && strings.Contains(tail, "question") {
			return "Needs input"
		}
		if strings.Contains(s, "worked for ") && (strings.HasPrefix(s, "─") || strings.HasPrefix(s, "•")) {
			return "Finished"
		}
	}
	return "Tracking"
}

func displayRows() ([]Pane, error) {
	rows, err := inventory()
	for i, p := range rows {
		if p.State == "Tracking" && p.Observed != "" {
			rows[i].State = p.Observed
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rank(rows[i].State) < rank(rows[j].State) })
	return rows, err
}
