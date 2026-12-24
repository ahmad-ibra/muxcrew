package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// This bounded journal lives in the pane option, alongside the agent identity.
type activity struct {
	Focused   bool            `json:",omitempty"`
	History   []activityEntry `json:",omitempty"`
	Visited   int64           `json:",omitempty"`
	TurnStart int64           `json:",omitempty"`
	Outcome   string          `json:",omitempty"`
	Draft     string          `json:",omitempty"`
}
type activityEntry struct {
	At   int64
	Text string
}

func (a *activity) remember(now int64, detail string) {
	detail = summary(detail)
	if n := len(a.History); n > 0 && a.History[n-1].Text == detail {
		return
	}
	a.History = append(a.History, activityEntry{now, detail})
	if len(a.History) > 16 {
		a.History = a.History[len(a.History)-16:]
	}
}
func relativeTime(stamp, now int64) string {
	t := age(stamp, now)
	if t == "now" {
		return t
	}
	return t + " ago"
}
func (e event) command() string {
	var args struct{ Command, Cmd string }
	_ = json.Unmarshal(e.Input, &args)
	switch strings.TrimPrefix(strings.ToLower(e.Tool), "functions.") {
	case "bash", "exec_command", "shell_command":
		if args.Command != "" {
			return args.Command
		}
		return args.Cmd
	}
	return ""
}
func (e event) operation() string {
	var args struct {
		FilePath, Path, Pattern, Workdir string
		File                             string `json:"file_path"`
	}
	_ = json.Unmarshal(e.Input, &args)
	switch strings.TrimPrefix(strings.ToLower(e.Tool), "functions.") {
	case "bash", "exec_command", "shell_command":
		if command := e.command(); command != "" {
			if args.Workdir != "" {
				command += " in " + args.Workdir
			}
			return summary(command)
		}
	case "read", "edit", "write", "multiedit", "grep", "glob":
		for _, arg := range []string{args.File, args.FilePath, args.Pattern, args.Path} {
			if arg != "" {
				return summary(e.Tool + " " + arg)
			}
		}
	}
	return summary(e.Tool)
}

func (e event) toolOutcome(op string) string {
	var result struct {
		ExitCode    *int `json:"exit_code"`
		ExitStatus  *int `json:"exitCode"`
		Stdout      string
		Interrupted bool
		FilePath    string
	}
	if json.Unmarshal(e.Result, &result) != nil {
		return ""
	}
	if result.Interrupted {
		return summary("Interrupted: " + op)
	}
	code := result.ExitCode
	if code == nil {
		code = result.ExitStatus
	}
	// Trust gh output only when nothing else in the command could have produced it.
	command := strings.TrimSpace(e.command())
	plain := !strings.ContainsAny(command, "|&;<>$`\n\r")
	if plain && strings.HasPrefix(command, "gh pr checks ") {
		var checks []struct{ Bucket string }
		if json.Unmarshal([]byte(result.Stdout), &checks) == nil && len(checks) > 0 {
			passed, failed, pending := 0, 0, 0
			for _, check := range checks {
				switch check.Bucket {
				case "pass":
					passed++
				case "fail", "cancel":
					failed++
				case "pending":
					pending++
				}
			}
			if passed+failed+pending == len(checks) {
				detail := fmt.Sprintf("%d/%d checks passed", passed, len(checks))
				if failed > 0 {
					detail += fmt.Sprintf(" · %d failed", failed)
				}
				if pending > 0 {
					detail += fmt.Sprintf(" · %d pending", pending)
				}
				return detail
			}
		}
	}
	if plain && strings.HasPrefix(command, "gh pr create") && code != nil && *code == 0 {
		url := strings.TrimSpace(result.Stdout)
		if match := pullRequestURL.FindString(url); match != "" && match == url {
			return summary("Opened " + url)
		}
	}
	if code != nil {
		return summary(fmt.Sprintf("Exit %d · %s", *code, op))
	}
	switch strings.TrimPrefix(strings.ToLower(e.Tool), "functions.") {
	case "edit", "write", "multiedit":
		if result.FilePath != "" {
			return summary("Updated " + result.FilePath)
		}
	}
	return ""
}

var pullRequestURL = regexp.MustCompile(`https://github\.com/[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+/pull/[0-9]+\b`)

// Questions are attributed to the final reply. They don't block the agent like a permission hook.
func replyDetail(message, outcome string) string {
	lines := strings.Split(strings.TrimSpace(message), "\n")
	if line := strings.TrimSpace(lines[len(lines)-1]); strings.HasSuffix(line, "?") {
		if j := strings.LastIndex(line, ". "); j >= 0 {
			line = line[j+2:]
		}
		return summary("Agent asked: " + line)
	}
	link := pullRequestURL.FindString(message)
	if link != "" {
		if outcome != "" {
			return summary(link + " · " + outcome)
		}
		return summary(link)
	}
	return outcome
}
