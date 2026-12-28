package probe

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// slowChecker reports dead once released, or when its context ends.
type slowChecker struct{ entered, release chan struct{} }

func (c *slowChecker) Type() core.CheckType      { return core.CheckTCP }
func (c *slowChecker) Validate(*core.Soul) error { return nil }
func (c *slowChecker) Judge(ctx context.Context, soul *core.Soul) (*core.Judgment, error) {
	c.entered <- struct{}{}
	select {
	case <-c.release:
		return failJudgment(soul, errors.New("target is down")), nil
	case <-ctx.Done():
		return failJudgment(soul, ctx.Err()), nil
	}
}

func newSlowEngine(t *testing.T) (*Engine, *slowChecker, chan *core.Judgment) {
	t.Helper()
	checker := &slowChecker{entered: make(chan struct{}, 4), release: make(chan struct{}, 4)}
	registry := NewCheckerRegistry()
	registry.Register(checker)
	recorded := make(chan *core.Judgment, 4)
	e := NewEngine(EngineOptions{Registry: registry, Store: &mockProbeStorage{}, Logger: newTestProbeLogger(),
		OnJudgment: func(j *core.Judgment) { recorded <- j }})
	t.Cleanup(e.Stop)
	return e, checker, recorded
}

// A cluster node reloads its souls from storage at least once a minute and on
// every change of any monitor. An identical copy must not discard the result of
// a check that is running: a slow failure was then never recorded.
func TestReassigningAnUnchangedSoulKeepsTheRunningCheck(t *testing.T) {
	for _, tc := range []struct {
		name   string
		target string
		want   bool
	}{{"unchanged", "a:1", true}, {"edited", "b:1", false}} {
		t.Run(tc.name, func(t *testing.T) {
			e, checker, recorded := newSlowEngine(t)
			load := func(target string) []*core.Soul {
				return []*core.Soul{{ID: "slow", Type: core.CheckTCP, Target: target, Enabled: true, Tags: []string{"x"},
					Weight: core.Duration{Duration: time.Hour}, TCP: &core.TCPConfig{BannerMatch: "x"}}}
			}
			e.AssignSouls(load("a:1"))
			<-checker.entered
			e.AssignSouls(load(tc.target))
			checker.release <- struct{}{}
			select {
			case <-recorded:
				if !tc.want {
					t.Error("the result for the old target was recorded")
				}
			case <-time.After(300 * time.Millisecond):
				if tc.want {
					t.Error("the result was discarded")
				}
			}
		})
	}
}

// "Check now" on a target that does not answer in time answered with an
// internal error instead of the dead judgment it had just stored.
func TestForceCheckReturnsTheTimeoutAsAJudgment(t *testing.T) {
	e, checker, recorded := newSlowEngine(t)
	soul := &core.Soul{ID: "hang", Type: core.CheckTCP, Target: "a:1", Timeout: core.Duration{Duration: 50 * time.Millisecond}}
	e.souls[soul.ID] = &soulRunner{soul: soul, interval: time.Hour, ticker: time.NewTicker(time.Hour), cancel: func() {}}

	checker.release <- struct{}{}
	if j, err := e.ForceCheck("hang"); err != nil || j.Status != core.SoulDead {
		t.Fatalf("control: ForceCheck = %v, %v", j, err)
	}
	j, err := e.ForceCheck("hang")
	if err != nil {
		t.Fatalf("ForceCheck error = %v, want a dead judgment (%d recorded)", err, len(recorded))
	}
	if j.Status != core.SoulDead || e.souls["hang"].getStatus() != core.SoulDead {
		t.Errorf("judgment %s, runner %s, want dead", j.Status, e.souls["hang"].getStatus())
	}
}
