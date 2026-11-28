package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func hostJudgment(id string, at time.Time, cpu, mem float64, disks ...core.HostDisk) *core.Judgment {
	return &core.Judgment{ID: id, SoulID: "host", Timestamp: at, Status: core.SoulAlive,
		Details: &core.JudgmentDetails{Host: &core.HostMetrics{CPU: cpu, Memory: mem, Swap: 1, Load1: cpu / 10, Disks: disks}}}
}

func TestBuildSoulMetricsBucketsAverageAndPeak(t *testing.T) {
	to := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	from := to.Add(-time.Hour) // 120 buckets of 30s
	js := []*core.Judgment{
		hostJudgment("a", from.Add(5*time.Second), 10, 50, core.HostDisk{Mount: "/", Percent: 40}),
		hostJudgment("b", from.Add(20*time.Second), 30, 60, core.HostDisk{Mount: "/", Percent: 41}, core.HostDisk{Mount: "/data", Percent: 90}),
		hostJudgment("c", from.Add(35*time.Second), 90, 70), // next bucket
		{ID: "no-host", SoulID: "host", Timestamp: from.Add(40 * time.Second), Status: core.SoulDead, Details: &core.JudgmentDetails{}},
		{ID: "nil-details", SoulID: "host", Timestamp: from.Add(41 * time.Second)},
		hostJudgment("old", from.Add(-time.Minute), 99, 99), // outside the window
	}
	m := buildSoulMetrics("host", js, from, to)

	if m.StepSeconds != 30 || m.Samples != 3 {
		t.Fatalf("step=%d samples=%d", m.StepSeconds, m.Samples)
	}
	if len(m.CPU) != 2 {
		t.Fatalf("cpu buckets = %+v", m.CPU)
	}
	if first := m.CPU[0]; first.T != from.Unix() || first.Avg != 20 || first.Max != 30 {
		t.Fatalf("first bucket must average 10 and 30 and peak at 30: %+v", first)
	}
	if second := m.CPU[1]; second.T != from.Add(30*time.Second).Unix() || second.Avg != 90 {
		t.Fatalf("second bucket: %+v", second)
	}
	if m.Memory[0].Avg != 55 || m.Load1[1].Avg != 9 {
		t.Fatalf("memory/load: %+v %+v", m.Memory, m.Load1)
	}
	if len(m.Disks) != 2 || m.Disks[0].Mount != "/" || m.Disks[1].Mount != "/data" {
		t.Fatalf("disks must be one series per mount, sorted: %+v", m.Disks)
	}
	if len(m.Disks[0].Points) != 1 || m.Disks[0].Points[0].Avg != 40.5 || len(m.Disks[1].Points) != 1 {
		t.Fatalf("disk points: %+v", m.Disks)
	}
}

func TestBuildSoulMetricsEmptyIsNotNull(t *testing.T) {
	to := time.Now().UTC()
	m := buildSoulMetrics("host", nil, to.Add(-time.Hour), to)
	out, _ := json.Marshal(m)
	for _, k := range []string{`"cpu":[]`, `"memory":[]`, `"swap":[]`, `"load1":[]`, `"disks":[]`} {
		if !strings.Contains(string(out), k) {
			t.Fatalf("%s must serialise as an empty array, got %s", k, out)
		}
	}
}

func TestBuildSoulMetricsCapsDistinctMounts(t *testing.T) {
	to := time.Now().UTC()
	var disks []core.HostDisk
	for i := 0; i < core.MaxAgentDisks+10; i++ {
		disks = append(disks, core.HostDisk{Mount: "/m" + string(rune('A'+i%26)) + string(rune('a'+i/26)), Percent: 1})
	}
	m := buildSoulMetrics("host", []*core.Judgment{hostJudgment("a", to.Add(-time.Minute), 1, 1, disks...)}, to.Add(-time.Hour), to)
	if len(m.Disks) != core.MaxAgentDisks {
		t.Fatalf("mount series are capped at %d, got %d", core.MaxAgentDisks, len(m.Disks))
	}
}

func metricsServer(store *mockStorage) *RESTServer {
	server := soulUptimeServer(store)
	server.router.Handle("GET", "/api/v1/souls/:id/metrics", server.requireAuth(server.handleSoulMetrics))
	return server
}

func getMetrics(server *RESTServer, path string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("GET", path, nil)
	req.Header.Set("Authorization", "Bearer valid-token")
	rec := httptest.NewRecorder()
	server.router.ServeHTTP(rec, req)
	return rec
}

func TestSoulMetricsEndpoint(t *testing.T) {
	store := newMockStorage()
	store.souls["host"] = &core.Soul{ID: "host", Name: "web-01", Type: core.CheckHeartbeat, WorkspaceID: "default", Agent: &core.AgentConfig{}}
	store.souls["plain"] = &core.Soul{ID: "plain", Name: "cron", Type: core.CheckHeartbeat, WorkspaceID: "default"}
	store.souls["http"] = &core.Soul{ID: "http", Name: "site", Type: core.CheckHTTP, WorkspaceID: "default"}
	store.souls["other"] = &core.Soul{ID: "other", Name: "x", Type: core.CheckHeartbeat, WorkspaceID: "someone-else", Agent: &core.AgentConfig{}}
	now := time.Now()
	store.judgments["a"] = hostJudgment("a", now.Add(-10*time.Minute), 25, 40, core.HostDisk{Mount: "/", Percent: 55})
	store.judgments["b"] = hostJudgment("b", now.Add(-5*time.Minute), 35, 42, core.HostDisk{Mount: "/", Percent: 56})
	store.judgments["old"] = hostJudgment("old", now.Add(-3*time.Hour), 99, 99) // outside 1h
	server := metricsServer(store)

	rec := getMetrics(server, "/api/v1/souls/host/metrics?range=1h")
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var m SoulMetrics
	if err := json.Unmarshal(rec.Body.Bytes(), &m); err != nil {
		t.Fatal(err)
	}
	if m.SoulID != "host" || m.Samples != 2 || len(m.CPU) != 2 || len(m.Disks) != 1 || m.Disks[0].Mount != "/" {
		t.Fatalf("metrics = %+v", m)
	}
	if got := m.To.Sub(m.From); got != time.Hour {
		t.Fatalf("window = %s", got)
	}

	// Default is 24h, which also reaches the 3h-old reading.
	var wide SoulMetrics
	_ = json.Unmarshal(getMetrics(server, "/api/v1/souls/host/metrics").Body.Bytes(), &wide)
	if wide.Samples != 3 || wide.To.Sub(wide.From) != 24*time.Hour {
		t.Fatalf("default range: samples=%d window=%s", wide.Samples, wide.To.Sub(wide.From))
	}

	for path, want := range map[string]int{
		"/api/v1/souls/host/metrics?range=30d":   http.StatusBadRequest,
		"/api/v1/souls/host/metrics?range=1y":    http.StatusBadRequest,
		"/api/v1/souls/plain/metrics":            http.StatusBadRequest, // heartbeat without an agent block
		"/api/v1/souls/http/metrics":             http.StatusBadRequest,
		"/api/v1/souls/missing/metrics":          http.StatusNotFound,
		"/api/v1/souls/other/metrics":            http.StatusForbidden,
		"/api/v1/souls/host/metrics?range=1h&x=": http.StatusOK,
	} {
		if got := getMetrics(server, path).Code; got != want {
			t.Errorf("%s: got %d, want %d", path, got, want)
		}
	}
}
