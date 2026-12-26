package storage

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Listing the last runs decoded every stored run of the journey. The newest are
// now picked by key, which must hold for both key shapes and skip bad records.
func TestJourneyRunsAreReadNewestFirst(t *testing.T) {
	ctx := context.Background()
	db := newTestDB(t)
	for _, run := range []core.JourneyRun{{ID: "b", StartedAt: 2000}, {ID: "d", StartedAt: 10000}, {ID: "a", StartedAt: 1000}} {
		run.JourneyID, run.WorkspaceID = "j", "default"
		if err := db.SaveJourneyRun(ctx, &run); err != nil {
			t.Fatal(err)
		}
	}
	old, err := json.Marshal(core.JourneyRun{ID: "c", JourneyID: "j", StartedAt: 3000})
	if err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string][]byte{
		"default/journey-runs/j/3000":        old, // stored before keys had an ID
		"default/journey-runs/j/20000/bad":   []byte("{"),
		"default/journey-runs/j2/30000/next": old,
	} {
		if err := db.Put(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Delete("default/journey-runs/j/1000/a"); err != nil {
		t.Fatal(err)
	}

	for limit, want := range map[int]string{0: "[d c b]", 2: "[d c]", 9: "[d c b]"} {
		runs, err := db.QueryJourneyRuns(ctx, "", "j", limit)
		if err != nil {
			t.Fatal(err)
		}
		ids := []string{}
		for _, run := range runs {
			ids = append(ids, run.ID)
		}
		if got := fmt.Sprint(ids); got != want {
			t.Errorf("limit %d: runs %s, want %s", limit, got, want)
		}
	}
	for id, found := range map[string]bool{"b": true, "c": true, "a": false, "bad": false} {
		run, err := db.GetJourneyRun(ctx, "", "j", id)
		if (err == nil) != found || (found && run.ID != id) {
			t.Errorf("run %s = %+v, %v; want found=%v", id, run, err, found)
		}
	}
}
