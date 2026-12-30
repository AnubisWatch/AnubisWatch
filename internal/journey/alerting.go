package journey

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Alerter evaluates alert rules against a finished run (alert.Manager).
type Alerter interface {
	ProcessJudgment(soul *core.Soul, prevStatus core.SoulStatus, judgment *core.Judgment)
}

// SetAlerter makes scheduled runs go through the alert rules. Set it before
// any journey starts.
func (e *Executor) SetAlerter(a Alerter) {
	e.mu.Lock()
	e.alerter = a
	e.mu.Unlock()
}

// reportStatus hands a scheduled run to the alert rules as one check of a
// monitor that has the journey's ID and name.
func (e *Executor) reportStatus(ctx context.Context, journey *core.JourneyConfig, run *core.JourneyRun) {
	e.mu.RLock()
	alerter := e.alerter
	_, known := e.lastStatus[journey.ID]
	e.mu.RUnlock()
	if alerter == nil {
		return
	}
	stored := core.SoulUnknown
	if !known {
		stored = e.storedStatus(ctx, journey)
	}

	e.mu.Lock()
	// Start and Stop cancel a retired run under this lock.
	if ctx.Err() != nil {
		e.mu.Unlock()
		return
	}
	previous, known := e.lastStatus[journey.ID]
	if !known {
		previous = stored
	}
	e.lastStatus[journey.ID] = run.Status
	e.mu.Unlock()

	alerter.ProcessJudgment(
		&core.Soul{
			ID: journey.ID, Name: journey.Name, WorkspaceID: journey.WorkspaceID,
			Type: core.JourneyMonitorType, Enabled: true,
		},
		previous,
		&core.Judgment{
			ID: run.ID, SoulID: journey.ID, WorkspaceID: journey.WorkspaceID,
			JackalID: run.JackalID, Region: run.Region,
			Timestamp: time.UnixMilli(run.CompletedAt).UTC(),
			Duration:  time.Duration(run.Duration) * time.Millisecond,
			Status:    run.Status,
			Message:   hideVariables(runSummary(run), run.Variables),
		})
}

// storedStatus is the status of the newest stored run. A run that changes the
// status is always stored, so it is also the status of any run after it.
func (e *Executor) storedStatus(ctx context.Context, journey *core.JourneyConfig) core.SoulStatus {
	if e.db == nil {
		return core.SoulUnknown
	}
	runs, err := e.db.QueryJourneyRuns(ctx, journey.WorkspaceID, journey.ID, 1)
	if err != nil || len(runs) == 0 {
		return core.SoulUnknown
	}
	return runs[0].Status
}

// runSummary says in one line which step decided the run's status.
func runSummary(run *core.JourneyRun) string {
	if run.Status == core.SoulAlive {
		if len(run.Steps) == 1 {
			return "The step passed"
		}
		return fmt.Sprintf("All %d steps passed", len(run.Steps))
	}
	var first *core.JourneyStepResult
	more := 0
	for i := range run.Steps {
		if run.Steps[i].Status != run.Status {
			continue
		}
		if first == nil {
			first = &run.Steps[i]
		} else {
			more++
		}
	}
	if first == nil {
		return ""
	}
	verb := "failed"
	if run.Status == core.SoulDegraded {
		verb = "is degraded"
	}
	summary := fmt.Sprintf("Step %q %s", first.Name, verb)
	if first.Message != "" {
		summary += ": " + first.Message
	}
	switch {
	case more == 1:
		summary += " (and 1 more step)"
	case more > 1:
		summary += fmt.Sprintf(" (and %d more steps)", more)
	}
	return summary
}

// minHiddenValue keeps short values such as "1" or "en" readable: hiding them
// would garble the message, and nothing that short is a secret.
const minHiddenValue = 6

// hideVariables replaces the values of journey variables, such as a session
// token inside the address of a failed request: the message leaves the server.
func hideVariables(message string, variables map[string]string) string {
	names := make([]string, 0, len(variables))
	for name, value := range variables {
		if len(value) >= minHiddenValue {
			names = append(names, name)
		}
	}
	// Longest first: a value inside a longer one would leave the rest behind.
	sort.Slice(names, func(a, b int) bool {
		if la, lb := len(variables[names[a]]), len(variables[names[b]]); la != lb {
			return la > lb
		}
		return names[a] < names[b]
	})
	for _, name := range names {
		value := variables[name]
		for _, form := range []string{value, url.QueryEscape(value), url.PathEscape(value)} {
			message = strings.ReplaceAll(message, form, "${"+name+"}")
		}
	}
	return message
}
