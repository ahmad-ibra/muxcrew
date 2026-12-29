package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
