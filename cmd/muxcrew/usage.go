package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/gdamore/tcell/v2"
	"github.com/mattn/go-runewidth"
)

// The two reports are independent: a signed-out account can still have local token history.
type usageReport struct {
	report   string
	provider string
	rows     []providerUsage
	err      error
}

type quotaWindow struct {
	UsedPercent   *float64
	WindowMinutes int
	ResetsAt      time.Time
}

type providerBudget struct {
	Used, Limit  *float64
	CurrencyCode string
	Period       string
	ResetsAt     time.Time
}

type providerUsage struct {
	Provider                     string
	Error                        json.RawMessage
	Last30DaysTokens             *int64
	Last30DaysCostUSD            *float64
	HistoryCoverageIsEstablished *bool
	IncompleteRequestCount       int
	Coverage                     struct{ Priced, Unpriced int }
	Usage                        *struct {
		Primary, Secondary, Tertiary *quotaWindow
		ProviderCost                 *providerBudget
		UpdatedAt                    time.Time
	}
	Credits *struct {
		Remaining            *float64
		BalanceReadSucceeded *bool
		BalanceIsWorkspace   bool
	}
}

type usageView struct {
	results       chan usageReport
	cancel        context.CancelFunc
	cost          *usageReport
	limits        map[string]*usageReport
	missing       bool
	offset, frame int
}

func readUsage(ctx context.Context, bin, report, provider string) usageReport {
	args := []string{report, "--provider", provider, "--format", "json"}
	if report == "cost" {
		args = append(args, "--days", "30", "--provider-native-only")
	} else {
		args = append(args, "--source", "cli")
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
	data, runErr := cmd.Output()
	result := usageReport{report: report, provider: provider}
	// CodexBar can exit nonzero while returning usable rows for the other provider.
	if ctx.Err() != nil {
		result.err = ctx.Err()
	} else if err := json.Unmarshal(data, &result.rows); err != nil || len(result.rows) == 0 {
		result.rows = nil
		result.err = runErr
		if result.err == nil {
			result.err = errors.New("no usage data")
		}
	}
	return result
}

func (v *view) openUsage() {
	if v.usage != nil {
		v.usage.close()
	}
	u := &usageView{results: make(chan usageReport, 3), limits: make(map[string]*usageReport)}
	v.usage = u
	bin, err := exec.LookPath("codexbar")
	if err != nil {
		u.missing = true
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	u.cancel = cancel
	go func() { u.results <- readUsage(ctx, bin, "cost", "both") }()
	for _, provider := range []string{"codex", "claude"} {
		go func() { u.results <- readUsage(ctx, bin, "usage", provider) }()
	}
}

func (u *usageView) close() {
	if u.cancel != nil {
		u.cancel()
	}
}

func (u *usageView) poll() {
	for {
		select {
		case report := <-u.results:
			if report.report == "cost" {
				u.cost = &report
			} else {
				u.limits[report.provider] = &report
			}
		default:
			return
		}
	}
}

func (r *usageReport) row(provider string) *providerUsage {
	if r == nil {
		return nil
	}
	for i := range r.rows {
		p := &r.rows[i]
		if strings.EqualFold(p.Provider, provider) && (len(p.Error) == 0 || string(p.Error) == "null") {
			return p
		}
	}
	return nil
}

func (u *usageView) fallback(r *usageReport) string {
	switch {
	case r == nil:
		return spinner(u.frame) + " Loading"
	case errors.Is(r.err, context.DeadlineExceeded):
		return "Timed out · r to retry"
	default:
		return "Unavailable"
	}
}

func amount(n float64, unit string) string {
	switch strings.ToLower(unit) {
	case "usd":
		return fmt.Sprintf("$%.2f", n)
	case "credits":
		return fmt.Sprintf("%.2f credits", n)
	case "tokens":
		return fmt.Sprintf("%.0f tokens", n)
	default:
		return fmt.Sprintf("%.2f %s", n, unit)
	}
}

func tokenCount(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func resetLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return " · resets " + t.Local().Format("Jan 2 15:04")
}

type usageLine struct {
	label       string
	text        string
	heading     bool
	usedPercent *float64
}

func (u *usageView) lines(now time.Time) []usageLine {
	if u.missing {
		return []usageLine{{text: "Install the CodexBar CLI to read usage", heading: true}, {text: "brew tap steipete/tap"}, {text: "brew install --formula steipete/tap/codexbar"}, {text: "Then press r to refresh."}}
	}
	var lines []usageLine
	for _, provider := range []string{"codex", "claude"} {
		title := "Codex"
		if provider == "claude" {
			title = "Claude Code"
		}
		lines = append(lines, usageLine{text: title, heading: true})
		add := func(s string) { lines = append(lines, usageLine{text: s}) }
		metric := func(label, value string) { lines = append(lines, usageLine{label: label, text: value}) }
		c := u.cost.row(provider)
		tokens, spend := u.fallback(u.cost), u.fallback(u.cost)
		if c != nil {
			if c.Last30DaysTokens != nil && *c.Last30DaysTokens >= 0 {
				tokens = tokenCount(*c.Last30DaysTokens)
			}
			if c.Last30DaysCostUSD != nil && *c.Last30DaysCostUSD >= 0 && (c.Coverage.Unpriced == 0 || c.Coverage.Priced > 0) {
				spend = amount(*c.Last30DaysCostUSD, "USD")
			}
		}
		metric("Tokens · last 30 days", tokens)
		metric("Est. cost · last 30 days", spend)
		if c != nil && (c.HistoryCoverageIsEstablished != nil && !*c.HistoryCoverageIsEstablished || c.IncompleteRequestCount > 0) {
			add("Partial local history")
		}
		if c != nil && c.Coverage.Unpriced > 0 {
			add("Estimate excludes unpriced usage")
		}
		limits := u.limits[provider]
		p := limits.row(provider)
		shown := false
		if p != nil && p.Usage != nil {
			b := p.Usage.ProviderCost
			if b != nil && b.Limit != nil && *b.Limit > 0 && b.Used != nil && *b.Used >= 0 && b.CurrencyCode != "" {
				label := b.Period
				if label == "" {
					label = "Budget"
				}
				if b.ResetsAt.IsZero() || b.ResetsAt.After(now) {
					metric(label, fmt.Sprintf("%s of %s used", amount(*b.Used, b.CurrencyCode), amount(*b.Limit, b.CurrencyCode)))
					percent := (*b.Used / *b.Limit) * 100
					if !math.IsInf(percent, 0) {
						lines = append(lines, usageLine{usedPercent: &percent})
					}
					metric("Remaining", amount(math.Max(0, *b.Limit-*b.Used), b.CurrencyCode)+resetLabel(b.ResetsAt))
					shown = true
				}
			}
			for i, w := range []*quotaWindow{p.Usage.Primary, p.Usage.Secondary, p.Usage.Tertiary} {
				if w == nil || w.UsedPercent == nil || *w.UsedPercent < 0 || *w.UsedPercent > 100 || !w.ResetsAt.IsZero() && !w.ResetsAt.After(now) {
					continue
				}
				label := []string{"Primary limit", "Secondary limit", "Additional limit"}[i]
				switch {
				case w.WindowMinutes > 0 && w.WindowMinutes%1440 == 0:
					label = fmt.Sprintf("%d-day limit", w.WindowMinutes/1440)
				case w.WindowMinutes > 0 && w.WindowMinutes%60 == 0:
					label = fmt.Sprintf("%d-hour limit", w.WindowMinutes/60)
				case w.WindowMinutes > 0:
					label = fmt.Sprintf("%d-minute limit", w.WindowMinutes)
				}
				metric(label, fmt.Sprintf("%.1f%% remaining%s", 100-*w.UsedPercent, resetLabel(w.ResetsAt)))
				lines = append(lines, usageLine{usedPercent: w.UsedPercent})
				shown = true
			}
		}
		if p != nil && p.Credits != nil && p.Credits.Remaining != nil && p.Credits.BalanceReadSucceeded != nil && *p.Credits.BalanceReadSucceeded {
			label := "Credit balance"
			if p.Credits.BalanceIsWorkspace {
				label = "Workspace credit balance"
			}
			metric(label, amount(*p.Credits.Remaining, "credits"))
			shown = true
		}
		if !shown {
			metric("Plan limits", u.fallback(limits))
		}
		if shown && p.Usage != nil && !p.Usage.UpdatedAt.IsZero() {
			add("Limits as of " + p.Usage.UpdatedAt.Local().Format("Jan 2 15:04"))
		}
		add("")
	}
	return lines
}

// Keep the percentage readable even when only a few terminal columns are available.
func (v *view) drawUtilization(x, y, limit int, percent float64) {
	label := fmt.Sprintf("%.1f%% used", percent)
	style := pickerAccent
	switch {
	case percent >= 90:
		style = style.Foreground(tcell.NewHexColor(0xff927d))
	case percent >= 75:
		style = style.Foreground(tcell.NewHexColor(0xffcb75))
	}
	width := min(20, limit-x-len(label)-2)
	if width >= 4 {
		// Use eighth-blocks so small changes are visible even on narrow screens.
		eighths := int(math.Round(math.Min(percent, 100) * float64(width) * 8 / 100))
		whole, fraction := eighths/8, eighths%8
		v.line(x, y, limit, strings.Repeat("░", width), footerText)
		fill := strings.Repeat("█", whole)
		if fraction != 0 {
			fill += string([]rune(" ▏▎▍▌▋▊▉")[fraction])
		}
		v.line(x, y, limit, fill, style)
		x += width + 2
	}
	v.line(x, y, limit, label, style.Bold(true))
}

func (v *view) drawUsage() {
	s := v.screen
	s.Clear()
	w, h := s.Size()
	u := v.usage
	var lines []usageLine
	const valueColumn = 29
	for _, l := range u.lines(time.Now()) {
		if l.usedPercent != nil {
			lines = append(lines, l)
			continue
		}
		width := max(1, w-3)
		label := l.label
		if label != "" {
			if w < 60 || runewidth.StringWidth(label) >= valueColumn-3 {
				for _, part := range wrapText(label, width) {
					lines = append(lines, usageLine{text: part})
				}
				label = ""
			} else {
				width = w - valueColumn - 1
			}
		}
		for i, part := range wrapText(l.text, width) {
			row := usageLine{text: part, heading: l.heading}
			if label != "" {
				row.label = " "
				if i == 0 {
					row.label = label
				}
			}
			lines = append(lines, row)
		}
	}
	height := max(0, h-4)
	u.offset = min(u.offset, max(0, len(lines)-height))
	v.line(1, 0, w, "MuxCrew · Usage", pickerAccent.Bold(true))
	for i, l := range lines[u.offset:min(len(lines), u.offset+height)] {
		if l.usedPercent != nil {
			start := 1
			if w >= 60 {
				start = valueColumn
			}
			v.drawUtilization(start, i+2, w-1, *l.usedPercent)
			continue
		}
		style := tcell.StyleDefault
		if l.heading {
			style = pickerAccent.Bold(true)
		}
		x := 1
		if l.label != "" {
			v.line(1, i+2, valueColumn-1, l.label, footerText)
			x = valueColumn
		}
		v.line(x, i+2, w, l.text, style)
	}
	v.actionBar(shortcut{"r", "Refresh"}, shortcut{"Esc", "Back"}, false, shortcut{"j/k", "Scroll"})
	s.HideCursor()
	s.Show()
}
