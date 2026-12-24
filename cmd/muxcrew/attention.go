package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// The pane option disappears along with its pane. Identity checks also discard
// old events after an agent restarts or a Codex pane resumes another thread.
type attention struct {
	Agent    string
	PID      int
	Thread   string `json:",omitempty"`
	StoreDir string `json:",omitempty"` // Agent profile used by the hook.
	Project  string `json:",omitempty"` // Claude transcript directory under projects/.
	activity
	Kept      bool `json:",omitempty"`
	State     string
	Since     int64  `json:",omitempty"` // Nanoseconds identify a particular occurrence, including same-second turns.
	LastHook  int64  `json:",omitempty"`
	RequestID string `json:",omitempty"`
	Detail    string `json:",omitempty"`
	Seen      bool   `json:",omitempty"`
	Until     int64  `json:",omitempty"`
}

func readAttention(raw, agent string, pid int, title string) attention {
	var a attention
	if strings.HasPrefix(raw, "{") {
		_ = json.Unmarshal([]byte(raw), &a)
	} else {
		h := strings.Split(raw, ":")
		if len(h) == 3 || len(h) == 4 {
			a.Agent, a.State = h[0], h[2]
			a.PID, _ = strconv.Atoi(h[1])
			if len(h) == 4 {
				a.Thread = h[3]
			}
		}
	}
	if a.Agent != agent || a.PID != pid || agent == "Codex" && a.Thread != "" && !titleMatches(title, a.Thread) {
		return attention{Agent: agent, PID: pid, State: "Awaiting hook"}
	}
	switch a.State {
	case "Finished":
		a.State, a.Detail = "Ready", ""
	case "Tracking":
		a.State = "Awaiting hook"
	}
	return a
}

func summary(s string) string {
	r := []rune(strings.Join(strings.Fields(clean(s)), " "))
	if len(r) > 160 {
		return string(r[:159]) + "…"
	}
	return string(r)
}

func (e event) request() (id, detail string) {
	var input struct {
		Questions             []struct{ Question string }
		Question, Description string
	}
	_ = json.Unmarshal(e.Input, &input)
	if len(input.Questions) > 0 {
		detail = input.Questions[0].Question
	}
	for _, s := range []string{input.Question, input.Description, e.Message, e.Reason} {
		if detail == "" {
			detail = s
		}
	}
	id = e.ToolID
	if id == "" {
		id = e.RequestID
	}
	return summary(id), summary(detail)
}

func (a attention) transition(e event, thread string, now int64) (attention, bool) {
	state := e.state()
	id, detail := e.request()
	op := e.operation()
	if state == "Needs input" && e.Kind == "PermissionRequest" && op != "" && (op != e.Tool || detail == "") {
		detail = summary("Approve " + op)
	}
	if thread != a.Thread {
		a.activity = activity{}
	}
	changed := state != a.State || thread != a.Thread
	if state == "Needs input" && !changed {
		// One request may arrive as PreToolUse, PermissionRequest and Notification.
		changed = id != "" && a.RequestID != "" && id != a.RequestID ||
			id == "" && a.RequestID == "" && detail != "" && a.Detail != "" && detail != a.Detail && e.Kind != "Notification"
	}
	if changed || a.Since == 0 {
		a = attention{activity: a.activity, Agent: a.Agent, PID: a.PID, Thread: thread, State: state, Since: now}
	}
	a.LastHook = now
	switch e.Kind {
	case "SessionStart":
		a.TurnStart, a.Outcome = 0, ""
		a.Detail = "Session started"
	case "Interrupt":
		a.Detail = "Turn interrupted"
	case "StopFailure":
		a.Detail = "Turn stopped after an error"
		if reason := summary(e.Reason); reason != "" {
			a.Detail = summary("Stopped: " + reason)
		}
	case "UserPromptSubmit":
		a.TurnStart = now
		a.Outcome = ""
		a.Detail = "Processing prompt"
	case "PreToolUse", "PostToolUse":
		a.Outcome = ""
		if tool := op; state == "Working" && tool != "" {
			if e.Kind == "PreToolUse" {
				a.Detail = "Running " + tool
			} else {
				a.Detail = "Last tool: " + tool
				if outcome := e.toolOutcome(tool); outcome != "" {
					a.Detail, a.Outcome = outcome, outcome
				}
			}
		}
	case "Stop":
		if message := replyDetail(e.LastMessage, a.Outcome); a.Detail == "" || message != "" && e.LastMessage != "" {
			a.Detail = message
		}
		if a.Detail == "" {
			a.Detail = "Reply ready"
		}
	}
	if state == "Needs input" {
		if id != "" {
			a.RequestID = id
		}
		if detail != "" && (a.Detail == "" || e.Kind != "Notification") {
			a.Detail = detail
		}
	}
	if a.Detail != "" {
		a.remember(now, a.Detail)
	}
	return a, changed && (state == "Needs input" || state == "Ready")
}

func (s server) save(id string, a attention) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = s.run("set-option", "-p", "-t", id, "@muxcrew_hook", string(data))
	return err
}

func localServer() (server, error) {
	socket, err := tm("display-message", "-p", "#{socket_path}")
	return server(socket), err
}

func (s server) locked(fn func([]Pane) error) error {
	dir, err := os.Open(filepath.Dir(string(s)))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err = syscall.Flock(int(dir.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	rows, err := s.panes()
	if err != nil {
		return err
	}
	return fn(rows)
}

func (p Pane) inboxReply() bool { return p.State == "Ready" && (!p.Seen || p.Kept) }

func waiting(p Pane, now int64) bool { return p.State == "Needs input" && p.Until <= now }

type agentCounts struct {
	total, input, replies, working int
}

func countAgents(rows []Pane, now int64) agentCounts {
	c := agentCounts{total: len(rows)}
	for _, p := range rows {
		switch {
		case waiting(p, now):
			c.input++
		case p.inboxReply():
			c.replies++
		case p.State == "Working":
			c.working++
		}
	}
	return c
}

func (c agentCounts) statusBar() string {
	if c.total == 0 {
		return ""
	}
	inbox := fmt.Sprintf("Inbox %d", c.input+c.replies)
	if c.input > 0 {
		inbox += fmt.Sprintf(" (%d input)", c.input)
	}
	return fmt.Sprintf("%s · %d working", inbox, c.working)
}

func (c agentCounts) inboxLabel() string {
	var parts []string
	if c.input == 1 {
		parts = append(parts, "1 needs input")
	} else if c.input > 0 {
		parts = append(parts, fmt.Sprintf("%d need input", c.input))
	}
	if c.replies == 1 {
		parts = append(parts, "1 reply")
	} else if c.replies > 1 {
		parts = append(parts, fmt.Sprintf("%d replies", c.replies))
	}
	return strings.Join(parts, " · ")
}

func inboxRows(rows []Pane, now int64) []Pane {
	var queue []Pane
	for _, p := range rows {
		if waiting(p, now) || p.inboxReply() {
			queue = append(queue, p)
		}
	}
	sort.SliceStable(queue, func(i, j int) bool {
		if queue[i].State != queue[j].State {
			return queue[i].State == "Needs input"
		}
		return queue[i].Since < queue[j].Since
	})
	return queue
}
func nextWaiting(rows []Pane, current string, now int64) (Pane, bool) {
	queue := inboxRows(rows, now)
	if len(queue) == 0 {
		return Pane{}, false
	}
	for i, p := range queue {
		if p.ID == current {
			return queue[(i+1)%len(queue)], true
		}
	}
	return queue[0], true
}

func jumpWaiting(client string) error {
	var err error
	var found bool
	duringWork(func() {
		var current string
		current, err = tm("display-message", "-p", "-c", client, "#{pane_id}")
		if err != nil {
			return
		}
		var s server
		s, err = localServer()
		if err != nil {
			return
		}
		var rows []Pane
		rows, err = s.panes()
		if err != nil {
			return
		}
		var p Pane
		p, found = nextWaiting(rows, current, time.Now().UnixNano())
		if found {
			err = s.jump(client, p)
		}
	}, func(frame int) {
		tm("display-message", "-c", client, "-d", "250", "MuxCrew  "+spinner(frame)+" Finding next agent")
	})
	if err == nil && !found {
		_, err = tm("display-message", "-c", client, "MuxCrew: inbox is clear")
	}
	return err
}

func (s server) clients(format string) ([]string, error) {
	out, err := s.run("list-clients", "-F", format)
	return strings.Fields(out), err
}

func (s server) refresh() {
	names, _ := s.clients("#{client_name}")
	for _, c := range names {
		_, _ = s.run("refresh-client", "-S", "-t", c)
	}
}

func visitVisible(s server) error {
	seen := false
	err := s.locked(func(rows []Pane) error {
		visible, err := s.clients("#{pane_id}")
		if err != nil {
			return err
		}
		for _, p := range rows {
			focused := slices.Contains(visible, p.ID)
			if focused != p.Focused {
				if p.Focused && !focused {
					p.Visited = p.LastHook
				}
				p.Focused = focused
				if focused && p.State == "Ready" {
					p.Seen = true
				}
				if err := s.save(p.ID, p.attention); err != nil {
					return err
				}
				seen = true
			}
		}
		return nil
	})
	if seen {
		s.refresh()
	}
	return err
}

func (s server) markSeen(target Pane) error {
	if target.State != "Ready" || target.Seen {
		return nil
	}
	seen := false
	err := s.locked(func(rows []Pane) error {
		for _, p := range rows {
			if p.ID == target.ID && p.PID == target.PID && p.Agent == target.Agent && p.Thread == target.Thread && p.Since == target.Since && p.State == "Ready" && !p.Seen {
				p.Seen = true
				seen = true
				return s.save(p.ID, p.attention)
			}
		}
		return nil
	})
	if seen {
		s.refresh()
	}
	return err
}

func snooze(target Pane, minutes int) error {
	if minutes != 10 && minutes != 30 {
		return errors.New("choose 10 or 30 minutes")
	}
	s, err := localServer()
	if err != nil {
		return err
	}
	err = s.locked(func(rows []Pane) error {
		for _, p := range rows {
			if p.ID != target.ID || p.PID != target.PID || p.Agent != target.Agent || p.Thread != target.Thread || p.Since != target.Since || p.State != "Needs input" {
				continue
			}
			now := time.Now()
			if p.Since == 0 {
				p.Since = now.UnixNano()
			}
			p.Until = now.Add(time.Duration(minutes) * time.Minute).UnixNano()
			exe, err := os.Executable()
			if err != nil {
				return err
			}
			// The server owns the timer even after the picker closes. A later
			// request or a second snooze invalidates this exact deadline.
			job := fmt.Sprintf("%s remind %s %d", shellQuote(exe), shellQuote(p.ID), p.Until)
			if _, err = s.run("run-shell", "-b", "-d", strconv.Itoa(minutes*60), job); err != nil {
				return err
			}
			return s.save(p.ID, p.attention)
		}
		return errors.New("that request is no longer waiting")
	})
	if err == nil {
		s.refresh()
	}
	return err
}

func remind(s server, id string, until int64) error {
	var due *Pane
	err := s.locked(func(rows []Pane) error {
		for _, p := range rows {
			if p.ID == id && p.State == "Needs input" && p.Until == until && until > 0 {
				p.Until = 0
				if err := s.save(p.ID, p.attention); err != nil {
					return err
				}
				due = &p
			}
		}
		return nil
	})
	if due != nil {
		s.refresh()
		s.notify(*due, due.State)
	}
	return err
}

func age(ns, now int64) string {
	d := time.Duration(max(int64(0), now-ns))
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
}
func (p Pane) context(now int64) string {
	if p.Draft != "" {
		return "Draft · " + p.describe(now)
	}
	return p.describe(now)
}

func (p Pane) describe(now int64) string {
	switch {
	case p.State == "Needs input":
		parts := []string{}
		if p.Until > now {
			parts = append(parts, fmt.Sprintf("snoozed %dm", 1+(p.Until-now-1)/int64(time.Minute)))
		}

		if p.Detail != "" {
			parts = append(parts, p.Detail)
		} else if len(parts) == 0 {
			parts = append(parts, "Awaiting your response")
		}
		if p.Since > 0 && age(p.Since, now) != "now" {
			parts = append(parts, "waiting "+age(p.Since, now))
		}
		return strings.Join(parts, " · ")
	case p.State == "Awaiting hook":
		return "Awaiting an agent hook"
	}
	detail := p.Detail
	if detail == "" {
		switch p.State {
		case "Ready":
			detail = "Reply ready"
		case "Working":
			detail = "Processing turn"
		case "Idle":
			detail = "Ready for a prompt"
		}
	}
	stamp := p.Since
	if p.State == "Working" && p.TurnStart > 0 {
		return detail + " · turn started " + relativeTime(p.TurnStart, now)
	}
	if stamp > 0 {
		elapsed := age(stamp, now)
		if elapsed != "now" {
			elapsed += " ago"
		}
		detail += " · " + elapsed
	}
	if p.Kept {
		detail = "Kept · " + detail
	} else if p.State == "Ready" && !p.Seen {
		detail = "New reply · " + strings.TrimPrefix(detail, "Reply ready · ")
	}
	return detail
}
func (p Pane) health(now int64) string {
	if p.LastHook > 0 {
		return "Last hook: " + age(p.LastHook, now)
	}
	if p.State != "Awaiting hook" {
		return "Hook received · time unavailable"
	}
	return "Pane detected · awaiting first hook"
}
