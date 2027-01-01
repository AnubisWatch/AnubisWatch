package api

import (
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The metrics reported a paused or rarely checked monitor by its checks of the
// last day, and never the documented "embalmed".
func TestSoulStatusMetricIsTheCurrentStatus(t *testing.T) {
	now := time.Now()
	for name, tc := range map[string]struct {
		enabled, maintenance bool
		age                  time.Duration
		want, count          string
	}{
		"down":                    {true, false, time.Minute, "} 0\n", `{status="dead"} 1`},
		"paused while down":       {false, false, time.Minute, "} 3\n", `{status="unknown"} 1`},
		"down, checked weekly":    {true, false, 30 * time.Hour, "} 0\n", `{status="dead"} 1`},
		"down, under maintenance": {true, true, time.Minute, "} 4\n", `{status="embalmed"} 1`},
	} {
		t.Run(name, func(t *testing.T) {
			store := newMockStorage()
			store.souls["s1"] = &core.Soul{ID: "s1", Name: "api", WorkspaceID: "default", Enabled: tc.enabled}
			store.judgments["j"] = &core.Judgment{ID: "j", SoulID: "s1", Status: core.SoulDead, Timestamp: now.Add(-tc.age)}
			if tc.maintenance {
				store.windows["w"] = &core.MaintenanceWindow{ID: "w", Enabled: true, WorkspaceID: "default", SoulIDs: []string{"s1"},
					StartTime: now.Add(-time.Hour), EndTime: now.Add(time.Hour)}
			}
			out := (&RESTServer{store: store, logger: newTestLogger()}).buildSoulMetrics()
			_, line, _ := strings.Cut(out, "anubis_soul_status{")
			line, _, _ = strings.Cut(line, "\n")
			if !strings.HasSuffix(line+"\n", tc.want) || !strings.Contains(out, "anubis_soul_status_count"+tc.count) {
				t.Errorf("status line %q, want it to end in %q with %s", line, tc.want, tc.count)
			}
		})
	}
}
