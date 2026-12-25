package storage

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func maintenanceAt(t *testing.T, db *CobaltDB, start time.Time, length time.Duration, change func(*core.MaintenanceWindow)) {
	t.Helper()
	w := &core.MaintenanceWindow{ID: "w", Name: "w", WorkspaceID: "default", SoulIDs: []string{"up"}, Enabled: true, StartTime: start, EndTime: start.Add(length)}
	if change != nil {
		change(w)
	}
	if err := db.SaveMaintenanceWindow(w); err != nil {
		t.Fatalf("SaveMaintenanceWindow: %v", err)
	}
}

// Planned work lowered the uptime on the public status page although the SLA
// reports leave it out.
func TestUptimeHistoryLeavesMaintenanceOut(t *testing.T) {
	for _, live := range []bool{true, false} {
		name := "raw judgments"
		if live {
			name = "day summaries"
		}
		t.Run(name, func(t *testing.T) {
			db := newTestDB(t)
			defer db.Close()
			uptimeSoul(t, db)
			save := db.SaveJudgment
			if live {
				save = NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger()).SaveJudgment
			}
			for _, daysAgo := range []int{3, 2} {
				saveVia(t, save, utcDay(daysAgo).Add(8*time.Hour), core.SoulAlive, 9)
				saveVia(t, save, utcDay(daysAgo).Add(10*time.Hour+15*time.Minute), core.SoulDead, 10) // in the window
			}
			saveVia(t, save, utcDay(2).Add(12*time.Hour), core.SoulDead, 1) // after it
			if live {
				setLiveSince(t, db, utcDay(10))
			}
			maintenanceAt(t, db, utcDay(3).Add(10*time.Hour), time.Hour, func(w *core.MaintenanceWindow) { w.Recurring = "daily" })

			history := historyByDate(t, db, 7)
			if day := history[utcDay(3).Format("2006-01-02")]; day.Uptime != 100 || day.Status != "operational" {
				t.Errorf("day whose only failures were planned: %+v, want 100", day)
			}
			if day := history[utcDay(2).Format("2006-01-02")]; day.Uptime != 90 {
				t.Errorf("day with one unplanned failure: %+v, want 90", day)
			}
		})
	}
}

func TestUptimeHistoryIgnoresWindowsThatDoNotApply(t *testing.T) {
	for name, change := range map[string]func(*core.MaintenanceWindow){
		"disabled":      func(w *core.MaintenanceWindow) { w.Enabled = false },
		"other monitor": func(w *core.MaintenanceWindow) { w.SoulIDs = []string{"other"} },
	} {
		db := newTestDB(t)
		uptimeSoul(t, db)
		ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
		saveVia(t, ts.SaveJudgment, utcDay(2).Add(10*time.Hour), core.SoulDead, 5)
		setLiveSince(t, db, utcDay(10))
		maintenanceAt(t, db, utcDay(2).Add(9*time.Hour), 3*time.Hour, change)
		if day := historyByDate(t, db, 7)[utcDay(2).Format("2006-01-02")]; day.Uptime != 0 || day.Status != "dead" {
			t.Errorf("%s window: %+v, want 0", name, day)
		}
		db.Close()
	}
}

// Once retention has purged the hourly rollups a day cannot be taken apart;
// it keeps its recorded figure rather than turning into a day without data.
func TestUptimeHistoryKeepsDayWithoutHourlyRollups(t *testing.T) {
	db := newTestDB(t)
	defer db.Close()
	uptimeSoul(t, db)
	ts := NewTimeSeriesStore(db, core.TimeSeriesConfig{}, newTestLogger())
	saveVia(t, ts.SaveJudgment, utcDay(2).Add(8*time.Hour), core.SoulAlive, 3)
	saveVia(t, ts.SaveJudgment, utcDay(2).Add(10*time.Hour), core.SoulDead, 1)
	setLiveSince(t, db, utcDay(10))
	maintenanceAt(t, db, utcDay(2).Add(10*time.Hour), time.Hour, nil)
	for _, prefix := range []string{"default/ts/up/" + string(Resolution1Hour) + "/", "default/judgments/up/"} {
		keys, err := db.PrefixScan(prefix)
		if err != nil || len(keys) == 0 {
			t.Fatalf("PrefixScan %s: %d keys, %v", prefix, len(keys), err)
		}
		for key := range keys {
			if err := db.Delete(key); err != nil {
				t.Fatal(err)
			}
		}
	}
	if day := historyByDate(t, db, 7)[utcDay(2).Format("2006-01-02")]; day.Uptime != 75 {
		t.Errorf("day = %+v, want the recorded 75", day)
	}
}
