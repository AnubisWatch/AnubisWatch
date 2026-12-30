package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// scrapeStore serves the checks of a real store.
type scrapeStore struct {
	*mockStorage
	db    *storage.CobaltDB
	souls []*core.Soul
}

func (s *scrapeStore) ListWorkspacesNoCtx() ([]*core.Workspace, error) { return nil, nil }

func (s *scrapeStore) ListSoulsNoCtx(string, int, int) ([]*core.Soul, error) { return s.souls, nil }

func (s *scrapeStore) ListJudgmentsNoCtx(soulID string, start, end time.Time, limit int) ([]*core.Judgment, error) {
	return s.db.ListJudgmentsNoCtx(soulID, start, end, limit)
}

func (s *scrapeStore) TallyChecks(soulID string, ranges []core.TimeRange) ([]core.CheckTally, error) {
	return s.db.TallyChecks(soulID, ranges)
}

// Prometheus asks for /metrics every few seconds, and each answer decoded every
// check of the last 24 hours of every monitor to print two totals.
func TestMetricsScrapeDoesNotReadTheWholeDay(t *testing.T) {
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	now := time.Now().UTC()
	first := now.Truncate(time.Hour).Add(-30 * time.Hour)

	store := &scrapeStore{mockStorage: newMockStorage(), db: db}
	total, dead := 0, 0
	for n := range 3 {
		soul := &core.Soul{ID: fmt.Sprintf("shop-%d", n), WorkspaceID: "default", Name: "Shop", Type: core.CheckHTTP}
		store.souls = append(store.souls, soul)
		if err := db.SaveSoul(ctx, soul); err != nil {
			t.Fatal(err)
		}
		var checks []*core.Judgment
		hours := map[int64]*storage.JudgmentSummary{}
		for at := first; at.Before(now.Add(-time.Second)); at = at.Add(10 * time.Second) {
			if age := now.Sub(at); age > 24*time.Hour-time.Minute && age < 24*time.Hour+time.Minute {
				continue // would leave the window while the test runs
			}
			i := len(checks)
			status := core.SoulAlive
			if age := now.Sub(at); n == 0 && age > 10*time.Hour && age < 11*time.Hour {
				// An hour with trouble: slow checks are not failed ones.
				status = []core.SoulStatus{core.SoulDead, core.SoulDegraded}[i%2]
			}
			checks = append(checks, &core.Judgment{ID: fmt.Sprintf("j%d-%06d", n, i), SoulID: soul.ID,
				WorkspaceID: "default", Status: status, Duration: 20 * time.Millisecond, Timestamp: at})
			if now.Sub(at) < 24*time.Hour {
				total++
				if status == core.SoulDead {
					dead++
				}
			}
			hour := at.Truncate(time.Hour)
			sum := hours[hour.Unix()]
			if sum == nil {
				sum = &storage.JudgmentSummary{SoulID: soul.ID, WorkspaceID: "default", BucketTime: hour}
				hours[hour.Unix()] = sum
			}
			sum.Count++
			if status == core.SoulAlive {
				sum.SuccessCount++
			}
		}
		if err := db.SaveJudgments(ctx, checks); err != nil {
			t.Fatal(err)
		}
		records := map[string][]byte{"default/ts/" + soul.ID + "/live-since": []byte(first.Format(time.RFC3339Nano))}
		for unix, sum := range hours {
			data, _ := json.Marshal(sum)
			records[fmt.Sprintf("default/ts/%s/%s/%d", soul.ID, storage.Resolution1Hour, unix)] = data
		}
		if err := db.PutAll(records); err != nil {
			t.Fatal(err)
		}
	}

	allocated := func(read func()) int64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		read()
		runtime.ReadMemStats(&after)
		return int64(after.TotalAlloc - before.TotalAlloc)
	}
	day := allocated(func() {
		for _, soul := range store.souls {
			if _, err := db.ListJudgmentsNoCtx(soul.ID, now.Add(-24*time.Hour), now, 0); err != nil {
				t.Fatal(err)
			}
		}
	})
	server := &RESTServer{store: store}
	var out string
	start := time.Now()
	used := allocated(func() {
		out = server.buildSoulMetrics() + server.buildJudgmentMetrics() + server.buildLatencyMetrics()
	})
	t.Logf("scrape: %v, %d kB; the whole day: %d kB", time.Since(start), used>>10, day>>10)

	// Control: the numbers stay exact.
	for _, want := range []string{
		fmt.Sprintf("anubis_judgments_in_24h %d\n", total),
		fmt.Sprintf("anubis_judgments_failed_in_24h %d\n", dead),
		"anubis_latency_samples_total 300\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in\n%s", want, out)
		}
	}
	if used > day/2 {
		t.Errorf("EXPECTED: under %d kB per scrape ACTUAL: %d kB", day/2>>10, used>>10)
	}
}
