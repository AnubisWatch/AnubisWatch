package api

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Every bucket of the period is there, in order; one without checks is a gap,
// not a zero, and each check is in the bucket of its own time.
func TestDashboardChartBuckets(t *testing.T) {
	store := newMockStorage()
	store.souls["s"] = &core.Soul{ID: "s", WorkspaceID: "default"}
	now := time.Now().UTC()
	hour := now.Truncate(time.Hour)
	for i, at := range []time.Time{hour.Add(-2 * time.Hour), hour.Add(-2*time.Hour + 10*time.Minute), hour.Add(-26 * time.Hour)} {
		status := core.SoulAlive
		if i == 1 {
			status = core.SoulDead
		}
		store.judgments[string(rune('a'+i))] = &core.Judgment{ID: string(rune('a' + i)), SoulID: "s", Status: status, Timestamp: at, Duration: time.Duration(i+1) * 100 * time.Millisecond}
	}
	result, err := newTestServerWithStorage(store).queryJudgments(core.WidgetQuery{TimeRange: "24h"}, "default", time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	points := result.([]dashboardPoint)
	if len(points) != 24 {
		t.Fatalf("%d buckets, want 24", len(points))
	}
	for i, p := range points {
		if i > 0 && p.Time.Sub(points[i-1].Time) != time.Hour {
			t.Fatalf("bucket %d is at %v after %v", i, p.Time, points[i-1].Time)
		}
		if p.Time.Equal(hour.Add(-2 * time.Hour)) {
			if p.Count != 2 || p.Passed != 1 || p.Failed != 1 || *p.AvgLatency != 150 || *p.Uptime != 50 {
				t.Errorf("bucket = %+v", p)
			}
		} else if p.Count != 0 || p.AvgLatency != nil || p.Uptime != nil {
			t.Errorf("empty bucket = %+v", p)
		}
	}
}

func TestDashboardBucketLayout(t *testing.T) {
	now := time.Date(2026, 3, 10, 14, 30, 0, 0, time.UTC)
	for name, want := range map[string]struct {
		step time.Duration
		n    int
	}{"": {time.Hour, 24}, "1h": {5 * time.Minute, 12}, "6h": {time.Hour, 6}, "48h": {time.Hour, 48}, "2w": {24 * time.Hour, 14}, "30d": {24 * time.Hour, 30}} {
		first, step, n, err := dashboardBuckets(name, now, time.UTC)
		if err != nil || step != want.step || n != want.n {
			t.Errorf("%q = %v x %d, %v; want %v x %d", name, step, n, err, want.step, want.n)
		}
		if end := first.Add(time.Duration(n) * step); !end.After(now) || end.Sub(now) > step {
			t.Errorf("%q ends at %v, now is %v", name, end, now)
		}
	}
}

func TestWidgetQueryRefusesWhatIsNotMeasured(t *testing.T) {
	for _, q := range []core.WidgetQuery{
		{Source: "nope"}, {Source: "stats", Metric: "uptme"}, {Source: "judgments", TimeRange: "bogus"},
		{Source: "judgments", Metric: "latency", Aggregation: "p95"},
	} {
		if checkWidgetQuery(q) == nil {
			t.Errorf("%+v was accepted", q)
		}
	}
}
