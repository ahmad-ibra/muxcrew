package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gdamore/tcell/v2"
)

func TestUsageReports(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "codexbar")
	script := `#!/bin/sh
case "$*" in
'cost --provider both --format json --days 30 --provider-native-only')
  echo '[{"provider":"codex","last30DaysTokens":9123456,"last30DaysCostUSD":37.125,"historyCoverageIsEstablished":false,"coverage":{"priced":1,"unpriced":1}},{"provider":"claude","last30DaysTokens":0}]';;
'usage --provider codex --format json --source cli')
  echo '[{"provider":"codex","usage":{"primary":{"usedPercent":25,"windowMinutes":300},"secondary":{"usedPercent":99,"resetsAt":"2020-01-01T00:00:00Z"},"providerCost":{"limit":100,"used":31,"currencyCode":"Credits","period":"Monthly"}},"credits":{"remaining":0,"balanceReadSucceeded":false}},{"provider":"claude","error":{"code":1}}]'; exit 1;;
*) exit 64;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	u := usageView{}
	cost := readUsage(context.Background(), bin, "cost", "both")
	limits := readUsage(context.Background(), bin, "usage", "codex")
	u.cost = &cost
	u.limits = map[string]*usageReport{"codex": &limits, "claude": {}}
	var lines []string
	for _, l := range u.lines(time.Now()) {
		lines = append(lines, l.label+" "+l.text)
	}
	got := strings.Join(lines, "\n")
	for _, part := range []string{"9,123,456", "$37.12", "Partial local history", "Estimate excludes unpriced usage", "69.00 credits", "75.0% remaining", "Claude Code", "Tokens · last 30 days 0", "Est. cost · last 30 days Unavailable", "Plan limits Unavailable"} {
		if !strings.Contains(got, part) {
			t.Errorf("missing %q in %s", part, got)
		}
	}
	for _, absent := range []string{"Credit balance", "1.0% remaining", "$0.00"} {
		if strings.Contains(got, absent) {
			t.Errorf("unexpected %q in %s", absent, got)
		}
	}
}

func TestUsageCanCloseWhileFetching(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "codexbar"), []byte("#!/bin/sh\nexec /bin/sleep 30\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	v := view{}
	v.openUsage()
	old := v.usage
	v.openUsage()
	defer v.usage.close()
	for range 3 {
		select {
		case r := <-old.results:
			if r.err == nil {
				t.Error("cancelled request succeeded")
			}
		case <-time.After(4 * time.Second):
			t.Fatal("closing Usage left the request running")
		}
	}
}

func TestUsageCancelStopsHelperChildren(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")
	script := "#!/bin/sh\n/bin/sleep 30 &\necho $! > " + pidFile + "\nwait\n"
	if err := os.WriteFile(filepath.Join(dir, "codexbar"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan usageReport, 1)
	go func() { done <- readUsage(ctx, filepath.Join(dir, "codexbar"), "usage", "claude") }()
	var pid int
	for deadline := time.Now().Add(4 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("helper never started its child")
		}
		data, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
	}
	cancel()
	if r := <-done; r.err == nil {
		t.Error("cancelled request succeeded")
	}
	for deadline := time.Now().Add(4 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			syscall.Kill(pid, syscall.SIGKILL)
			t.Fatal("cancelling Usage left the helper's child running")
		}
	}
}

func TestUsageScreenUtilization(t *testing.T) {
	screen := tcell.NewSimulationScreen("UTF-8")
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()
	for _, tc := range []struct {
		name, limits, want string
		width              int
	}{
		{"credit budget", `{"usage":{"providerCost":{"used":50,"limit":200,"currencyCode":"credits"}}}`, strings.Repeat("█", 5) + strings.Repeat("░", 15) + "  25.0% used", 80},
		{"over budget", `{"usage":{"providerCost":{"used":125,"limit":100,"currencyCode":"USD"}}}`, strings.Repeat("█", 20) + "  125.0% used", 80},
		{"unused quota", `{"usage":{"primary":{"usedPercent":0}}}`, strings.Repeat("░", 20) + "  0.0% used", 48},
		{"fractional quota", `{"usage":{"secondary":{"usedPercent":12.5}}}`, "██▌" + strings.Repeat("░", 17) + "  12.5% used", 50},
		{"compact", `{"usage":{"tertiary":{"usedPercent":100}}}`, "███████  100.0% used", 22},
		{"label only", `{"usage":{"primary":{"usedPercent":75}}}`, "75.0% used", 15},
		{"balance only", `{"credits":{"remaining":20,"balanceReadSucceeded":true}}`, "", 80},
		{"expired quota", `{"usage":{"primary":{"usedPercent":30,"resetsAt":"2001-01-01T00:00:00Z"}}}`, "", 80},
		{"zero cap", `{"usage":{"providerCost":{"used":0,"limit":0,"currencyCode":"tokens"}}}`, "", 80},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var row providerUsage
			if err := json.Unmarshal([]byte(tc.limits), &row); err != nil {
				t.Fatal(err)
			}
			row.Provider = "claude"
			u := usageView{limits: map[string]*usageReport{"claude": {rows: []providerUsage{row}}}}
			screen.SetSize(tc.width, 45)
			v := view{usage: &u, screen: screen}
			v.drawUsage()
			var rendered strings.Builder
			for y := 0; y < 45; y++ {
				for x := 0; x < tc.width; x++ {
					r, _, _, _ := screen.GetContent(x, y)
					rendered.WriteRune(r)
				}
				rendered.WriteByte('\n')
			}
			got := rendered.String()
			if tc.want == "" {
				if strings.Contains(got, "% used") || strings.ContainsAny(got, "█░") {
					t.Errorf("unexpected meter:\n%s", got)
				}
			} else if !strings.Contains(got, tc.want) || strings.Count(got, "% used") != 1 {
				t.Errorf("want one meter containing %q:\n%s", tc.want, got)
			}
		})
	}
}
