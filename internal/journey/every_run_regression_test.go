package journey

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A scheduled run that read the same JSON values as the one before was not
// stored. One failure after nine good runs then read as 50% success, and the
// last run stayed at the time something had changed.
func TestEveryScheduledRunIsStored(t *testing.T) {
	var broken atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = io.WriteString(w, `{"value":"same"}`)
	}))
	defer srv.Close()
	db := newTestDB(t)
	defer db.Close()
	e := NewExecutor(db, newTestLogger())
	j := &core.JourneyConfig{ID: "steady", WorkspaceID: "default", Steps: []core.JourneyStep{{
		Name: "read", Type: core.CheckHTTP, Target: srv.URL, HTTP: &core.HTTPConfig{Method: "GET", ValidStatus: []int{200}},
		Extract: map[string]core.ExtractionRule{"value": {From: "body", Path: "$.value"}},
	}}}
	for i := 0; i < 10; i++ {
		broken.Store(i == 9)
		if e.executeJourneyRun(context.Background(), j, true) == nil {
			t.Fatalf("run %d was dropped", i+1)
		}
	}
	runs, err := e.ListRuns(context.Background(), "default", j.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	alive := 0
	for _, run := range runs {
		if run.Status == core.SoulAlive {
			alive++
		}
	}
	if len(runs) != 10 || alive != 9 {
		t.Errorf("stored %d runs, %d of them good; want 10 and 9", len(runs), alive)
	}
}
