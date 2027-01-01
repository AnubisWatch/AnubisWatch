package alert

import (
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// An incident opened before a maintenance window, or before its monitor was
// paused, went on notifying the next escalation stages.
func TestNoEscalationDuringMaintenanceOrPause(t *testing.T) {
	now := time.Now()
	window := func(start, end time.Time) *core.MaintenanceWindow {
		return &core.MaintenanceWindow{ID: "w", Enabled: true, WorkspaceID: "default", SoulIDs: []string{"s"}, StartTime: start, EndTime: end}
	}
	running := &core.Soul{ID: "s", WorkspaceID: "default", Enabled: true}
	paused := &core.Soul{ID: "s", WorkspaceID: "default"}
	for name, tc := range map[string]struct {
		soul   *core.Soul
		window *core.MaintenanceWindow
		level  int
	}{
		"running":                    {running, nil, 1},
		"monitor not found":          {nil, nil, 1},
		"window over":                {running, window(now.Add(-2*time.Hour), now.Add(-time.Hour)), 1},
		"in maintenance":             {running, window(now.Add(-time.Minute), now.Add(time.Hour)), 0},
		"in maintenance, not loaded": {nil, window(now.Add(-time.Minute), now.Add(time.Hour)), 0},
		"paused":                     {paused, nil, 0},
	} {
		t.Run(name, func(t *testing.T) {
			r := newReceiver()
			m := NewManager(&mockAlertStorage{channels: map[string]*core.AlertChannel{}, rules: map[string]*core.AlertRule{}, incidents: map[string]*core.Incident{}}, newTestLogger())
			if tc.window != nil {
				m.storage.(*mockAlertStorage).maintenance = []*core.MaintenanceWindow{tc.window}
			}
			m.dispatchers[core.ChannelWebHook] = r
			m.channels["boss"] = &core.AlertChannel{ID: "boss", Type: core.ChannelWebHook, Enabled: true, WorkspaceID: "default"}
			m.SetMonitorSource(func(string, string) *core.Soul { return tc.soul })
			withEscalation(m, stage("boss"))
			m.checkEscalations()
			if got := m.levelOf("i"); got != tc.level {
				t.Errorf("escalation level %d, want %d", got, tc.level)
			}
		})
	}
}
