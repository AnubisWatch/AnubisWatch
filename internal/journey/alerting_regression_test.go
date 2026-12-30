package journey

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

type reported struct {
	soul     core.Soul
	previous core.SoulStatus
	judgment core.Judgment
}

type recordingAlerter struct{ got []reported }

func (r *recordingAlerter) ProcessJudgment(soul *core.Soul, previous core.SoulStatus, j *core.Judgment) {
	r.got = append(r.got, reported{*soul, previous, *j})
}

// A failing journey was only shown on its page: no rule ever saw it.
func TestScheduledRunsReachTheAlertRules(t *testing.T) {
	var broken atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"id":"abc"}`))
	}))
	defer target.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// Extraction from JSON makes unchanged runs unsaved; they must still count.
	j := &core.JourneyConfig{
		ID: "j", Name: "Sign in", WorkspaceID: "team",
		Steps: []core.JourneyStep{{
			Name: "Open", Type: core.CheckHTTP, Target: target.URL,
			Timeout: core.Duration{Duration: 5 * time.Second},
			Extract: map[string]core.ExtractionRule{"id": {From: "body", Path: "id"}},
		}},
	}
	alerter := &recordingAlerter{}
	e := NewExecutor(db, logger)
	e.SetAlerter(alerter)
	ctx := context.Background()

	e.executeJourney(ctx, j)
	broken.Store(true)
	e.executeJourney(ctx, j)
	e.executeJourney(ctx, j)
	if _, err := e.RunOnce(ctx, j); err != nil {
		t.Fatal(err)
	}
	if len(alerter.got) != 3 {
		t.Fatalf("%d runs reported, want the 3 scheduled ones", len(alerter.got))
	}
	want := []struct{ previous, status core.SoulStatus }{
		{core.SoulUnknown, core.SoulAlive}, {core.SoulAlive, core.SoulDead}, {core.SoulDead, core.SoulDead},
	}
	for i, w := range want {
		if alerter.got[i].previous != w.previous || alerter.got[i].judgment.Status != w.status {
			t.Errorf("run %d = %s to %s, want %s to %s", i, alerter.got[i].previous, alerter.got[i].judgment.Status, w.previous, w.status)
		}
	}
	last := alerter.got[2]
	if last.soul.ID != "j" || last.soul.Name != "Sign in" || last.soul.WorkspaceID != "team" || last.soul.Type != core.JourneyMonitorType {
		t.Errorf("soul = %+v", last.soul)
	}
	if !strings.HasPrefix(last.judgment.Message, `Step "Open" failed: `) || !strings.Contains(last.judgment.Message, "500") {
		t.Errorf("message = %q", last.judgment.Message)
	}

	// After a restart the stored runs say the journey was down.
	broken.Store(false)
	restarted, after := NewExecutor(db, logger), &recordingAlerter{}
	restarted.SetAlerter(after)
	restarted.executeJourney(ctx, j)
	if len(after.got) != 1 || after.got[0].previous != core.SoulDead || after.got[0].judgment.Status != core.SoulAlive {
		t.Fatalf("after a restart = %+v, want dead to alive", after.got)
	}

	// A run that lost its schedule while in flight reports nothing.
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	restarted.executeJourney(cancelled, j)
	if len(after.got) != 1 {
		t.Error("a cancelled run was reported")
	}
}

func TestRunSummary(t *testing.T) {
	step := func(name string, status core.SoulStatus, message string) core.JourneyStepResult {
		return core.JourneyStepResult{Name: name, Status: status, Message: message}
	}
	for want, run := range map[string]*core.JourneyRun{
		"The step passed":    {Status: core.SoulAlive, Steps: []core.JourneyStepResult{step("a", core.SoulAlive, "")}},
		"All 2 steps passed": {Status: core.SoulAlive, Steps: []core.JourneyStepResult{step("a", core.SoulAlive, ""), step("b", core.SoulAlive, "")}},
		`Step "b" failed: refused (and 1 more step)`: {Status: core.SoulDead, Steps: []core.JourneyStepResult{
			step("a", core.SoulDegraded, "slow"), step("b", core.SoulDead, "refused"), step("c", core.SoulDead, "x")}},
		`Step "a" is degraded: slow`: {Status: core.SoulDegraded, Steps: []core.JourneyStepResult{step("a", core.SoulDegraded, "slow")}},
	} {
		if got := runSummary(run); got != want {
			t.Errorf("summary = %q, want %q", got, want)
		}
	}
}

func TestNotificationHidesVariableValues(t *testing.T) {
	got := hideVariables(`Get "http://x/?t=s3cr%2Fet-token&p=1": refused s3cr/et-token`, map[string]string{"token": "s3cr/et-token", "page": "1"})
	if want := `Get "http://x/?t=${token}&p=1": refused ${token}`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := hideVariables("key abcdef-rest", map[string]string{"a": "abcdef", "b": "abcdef-rest"}); got != "key ${b}" {
		t.Errorf("nested values: %q", got)
	}
}
