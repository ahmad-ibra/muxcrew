package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestRequestLifecycle(t *testing.T) {
	var e event
	if err := json.Unmarshal([]byte(`{"hook_event_name":"PreToolUse","tool_name":"AskUserQuestion","tool_use_id":"q1","tool_input":{"questions":[{"question":"Which region?\nUse the default?"}]}}`), &e); err != nil {
		t.Fatal(err)
	}
	a, alert := (attention{Agent: "Claude", PID: 12}).transition(e, "", 100)
	if !alert || a.Detail != "Which region? Use the default?" || a.Since != 100 {
		t.Fatal(a)
	}
	a.Until = 2000
	a, alert = a.transition(event{Kind: "Notification", Type: "permission_prompt", Message: "Waiting for you"}, "", 400)
	if alert || a.Since != 100 || a.LastHook != 400 || a.Until != 2000 || a.Detail != "Which region? Use the default?" {
		t.Fatal(a)
	}
	e.ToolID = "q2"
	a, alert = a.transition(e, "", 500)
	if !alert || a.Until != 0 || a.Since != 500 {
		t.Fatal(a)
	}
	a, _ = a.transition(event{Kind: "PostToolUse"}, "", 600)
	if a.Detail != "" || a.State != "Working" || a.Until != 0 {
		t.Fatal(a)
	}
	a, alert = a.transition(event{Kind: "Stop"}, "", 700)
	if !alert || a.Seen {
		t.Fatal(a)
	}
	a.Seen = true
	a, alert = a.transition(event{Kind: "Stop"}, "", 800)
	if alert || !a.Seen || a.LastHook != 800 {
		t.Fatal(a)
	}
}

func TestAttentionQueue(t *testing.T) {
	row := func(id string, start int64) Pane {
		return Pane{ID: id, attention: attention{State: "Needs input", Since: start}}
	}
	old, newer, snoozed := row("%1", 3), row("%2", 5), row("%3", 1)
	snoozed.Until = 99
	rows := []Pane{
		newer, snoozed, old,
		{ID: "%4", attention: attention{State: "Ready", Since: 2, Seen: true}},
		{ID: "%5", attention: attention{State: "Ready", Since: 1}},
		{ID: "%6", attention: attention{State: "Working"}},
	}
	if got := countAgents(rows, 50).inboxLabel(); got != "2 need input · 1 reply" {
		t.Fatal(got)
	}
	for current, want := range map[string]string{"%6": "%1", "%1": "%2", "%2": "%5", "%5": "%1", "%4": "%1"} {
		if p, ok := nextWaiting(rows, current, 50); !ok || p.ID != want {
			t.Fatalf("%s -> %s", current, p.ID)
		}
	}
	if p, _ := nextWaiting(rows, "", 100); p.ID != snoozed.ID {
		t.Fatal(p)
	}
}
func TestStatusBar(t *testing.T) {
	cases := []struct {
		name string
		rows []attention
		want string
	}{
		{"no agents", nil, ""},
		{"quiet agents", []attention{{State: "Awaiting hook"}, {State: "Idle"}, {State: "Ready", Seen: true}}, "Inbox 0 · 0 working"},
		{"work in progress", []attention{{State: "Working"}, {State: "Working"}}, "Inbox 0 · 2 working"},
		{"replies only", []attention{{State: "Ready"}, {State: "Ready", Kept: true, Seen: true}}, "Inbox 2 · 0 working"},
		{"mixed", []attention{{State: "Needs input", Until: 50}, {State: "Needs input", Until: 51}, {State: "Ready", Kept: true}, {State: "Working"}}, "Inbox 2 (1 input) · 1 working"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var panes []Pane
			for _, a := range tc.rows {
				panes = append(panes, Pane{attention: a})
			}
			if got := countAgents(panes, 50).statusBar(); got != tc.want {
				t.Fatalf("status bar = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestTrackingHealth(t *testing.T) {
	p := Pane{attention: readAttention("Codex:20:Finished", "Codex", 21, "")}
	if p.State != "Awaiting hook" || !strings.Contains(p.health(10), "awaiting first hook") {
		t.Fatal(p)
	}
	p.attention = readAttention("Codex:21:Finished", "Codex", 21, "")
	if p.State != "Ready" || !strings.Contains(p.health(10), "time unavailable") {
		t.Fatal(p)
	}
	p.attention, _ = p.attention.transition(event{Kind: "Stop"}, "", 100)
	if got := p.health(100 + int64(2*time.Minute)); got != "Last hook: 2m" {
		t.Fatal(got)
	}
}

func TestPickerDetails(t *testing.T) {
	now := int64(10 * time.Minute)
	var p Pane
	for _, tc := range []struct {
		payload string
		want    string
	}{
		{`{"hook_event_name":"SessionStart"}`, "Session started"},
		{`{"hook_event_name":"UserPromptSubmit"}`, "Processing prompt · turn started"},
		{`{"hook_event_name":"PreToolUse","tool_name":"Read"}`, "Running Read · turn started"},
		{`{"hook_event_name":"PostToolUse","tool_name":"Read"}`, "Last tool: Read · turn started"},
		{`{"hook_event_name":"Stop","last_assistant_message":"Updated the tests.\nAll passed."}`, "New reply"},
		{`{"hook_event_name":"Stop"}`, "New reply"},
		{`{"hook_event_name":"Interrupt"}`, "Turn interrupted"},
	} {
		var e event
		if err := json.Unmarshal([]byte(tc.payload), &e); err != nil {
			t.Fatal(err)
		}
		p.attention, _ = p.transition(e, "", now)
		want := tc.want + " · 2m ago"
		if strings.HasSuffix(tc.want, "turn started") {
			want = tc.want + " 2m ago"
		}
		if got := p.context(now + int64(2*time.Minute)); got != want {
			t.Errorf("%s: got %q", e.Kind, got)
		}
	}
	p.attention = attention{State: "Ready", Seen: true}
	if got := p.context(now); got != "Reply ready" {
		t.Fatal(got)
	}
}

func TestActivityDetailsAndIdentity(t *testing.T) {
	a := attention{Agent: "Codex", PID: 12, Thread: "one"}
	a.Draft = "next"
	update := func(raw string) {
		t.Helper()
		var e event
		if err := json.Unmarshal([]byte(raw), &e); err != nil {
			t.Fatal(err)
		}
		a, _ = a.transition(e, "one", a.LastHook+1)
	}
	update(`{"hook_event_name":"UserPromptSubmit"}`)
	update(`{"hook_event_name":"PreToolUse","tool_name":"functions.exec_command","tool_input":{"cmd":"go test ./...","workdir":"api"}}`)
	if a.Detail != "Running go test ./... in api" {
		t.Fatal(a.Detail)
	}
	update(`{"hook_event_name":"PermissionRequest","tool_name":"Bash","tool_input":{"command":"go test ./..."}}`)
	if a.Detail != "Approve go test ./..." {
		t.Fatal(a.Detail)
	}
	update(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"gh pr checks --json bucket"},"tool_response":{"stdout":"[{\"bucket\":\"pass\"},{\"bucket\":\"pass\"}]"}}`)
	update(`{"hook_event_name":"Stop","last_assistant_message":"I took a look. https://github.com/example/work/pull/21"}`)
	if a.Detail != "https://github.com/example/work/pull/21 · 2/2 checks passed" || a.Draft != "next" {
		t.Fatal(a)
	}
	update(`{"hook_event_name":"UserPromptSubmit"}`)
	update(`{"hook_event_name":"Stop","last_assistant_message":"I checked the docs.\nShould I publish them?"}`)
	if a.Detail != "Agent asked: Should I publish them?" || a.Outcome != "" {
		t.Fatal(a)
	}
	a.Outcome = "2/2 checks passed"
	before := len(a.History)
	update(`{"hook_event_name":"Stop"}`)
	if len(a.History) != before || a.Detail != "Agent asked: Should I publish them?" {
		t.Fatal("duplicate stop replaced the reply", a.Detail)
	}
	update(`{"hook_event_name":"UserPromptSubmit"}`)
	update(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"gh pr checks --json bucket"},"tool_response":{"stdout":"[{\"bucket\":\"pass\"}]"}}`)
	update(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"git push"},"tool_response":{"stdout":""}}`)
	update(`{"hook_event_name":"Stop","last_assistant_message":"Why did CI fail?\nThe cache key was stale. Pushed https://github.com/example/work/pull/3"}`)
	if a.Detail != "https://github.com/example/work/pull/3" {
		t.Fatal("superseded outcome or earlier question shown", a.Detail)
	}
	update(`{"hook_event_name":"UserPromptSubmit"}`)
	update(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"gh pr create --fill || echo https://github.com/example/work/pull/9"},"tool_response":{"exit_code":0,"stdout":"https://github.com/example/work/pull/9"}}`)
	if strings.HasPrefix(a.Detail, "Opened") {
		t.Fatal("compound command reported as an opened PR", a.Detail)
	}
	update(`{"hook_event_name":"PostToolUse","tool_name":"Bash","tool_input":{"command":"gh pr create --fill\necho https://github.com/example/work/pull/9"},"tool_response":{"exit_code":0,"stdout":"https://github.com/example/work/pull/9"}}`)
	if strings.HasPrefix(a.Detail, "Opened") {
		t.Fatal("two-line command reported as an opened PR", a.Detail)
	}
	if got := (Pane{attention: a}).context(a.LastHook); !strings.HasPrefix(got, "Draft · ") {
		t.Fatal("working row hides its draft", got)
	}
	a, _ = a.transition(event{Kind: "SessionStart"}, "two", 500)
	if len(a.History) != 1 || a.Draft != "" {
		t.Fatal("conversation inherited private activity")
	}
	for i := range 35 {
		a.remember(int64(i), fmt.Sprint(i))
	}
	if len(a.History) != 16 || a.History[0].Text != "19" {
		t.Fatal(a.History)
	}
}
