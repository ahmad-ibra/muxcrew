package main

import (
	"encoding/json"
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
		{ID: "%4", attention: attention{State: "Finished", Since: 2, Seen: true}},
		{ID: "%5", attention: attention{State: "Finished", Since: 1}},
		{ID: "%6", attention: attention{State: "Working"}},
	}
	if got := counts(rows, 50); got != "2 need input · 1 finished" {
		t.Fatal(got)
	}
	for current, want := range map[string]string{"%6": "%1", "%1": "%2", "%2": "%5", "%5": "%4", "%4": "%1"} {
		if p, ok := nextWaiting(rows, current, 50); !ok || p.ID != want {
			t.Fatalf("%s -> %s", current, p.ID)
		}
	}
	if p, _ := nextWaiting(rows, "", 100); p.ID != snoozed.ID {
		t.Fatal(p)
	}
}
func TestTrackingHealth(t *testing.T) {
	p := Pane{attention: readAttention("Codex:20:Finished", "Codex", 21, "")}
	if p.State != "Tracking" || !strings.Contains(p.health(10), "awaiting first hook") {
		t.Fatal(p)
	}
	p.attention = readAttention("Codex:21:Finished", "Codex", 21, "")
	if p.State != "Finished" || !strings.Contains(p.health(10), "time unavailable") {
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
		{`{"hook_event_name":"UserPromptSubmit"}`, "Processing prompt"},
		{`{"hook_event_name":"PreToolUse","tool_name":"Read"}`, "Running Read"},
		{`{"hook_event_name":"PostToolUse","tool_name":"Read"}`, "Last tool: Read"},
		{`{"hook_event_name":"Stop","last_assistant_message":"Updated the tests.\nAll passed."}`, "Updated the tests. All passed."},
		{`{"hook_event_name":"Stop"}`, "Updated the tests. All passed."},
		{`{"hook_event_name":"Interrupt"}`, "Turn interrupted"},
	} {
		var e event
		if err := json.Unmarshal([]byte(tc.payload), &e); err != nil {
			t.Fatal(err)
		}
		p.attention, _ = p.transition(e, "", now)
		if got := p.context(now + int64(2*time.Minute)); got != tc.want+" · 2m ago" {
			t.Errorf("%s: got %q", e.Kind, got)
		}
	}
	p.attention = attention{State: "Finished", Seen: true}
	if got := p.context(now); got != "Turn complete · seen" {
		t.Fatal(got)
	}
}
