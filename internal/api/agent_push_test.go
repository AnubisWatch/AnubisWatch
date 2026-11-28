package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

type agentRecord struct {
	soulID string
	sample core.AgentSample
	source string
}

// fakeAgentRecorder is a heartbeat recorder that also takes samples.
type fakeAgentRecorder struct {
	fakeHeartbeatRecorder
	samples []agentRecord
}

func (r *fakeAgentRecorder) RecordAgentSample(ctx context.Context, soul *core.Soul, sample core.AgentSample, source string) error {
	r.mu.Lock()
	r.samples = append(r.samples, agentRecord{soul.ID, sample, source})
	r.mu.Unlock()
	return r.RecordHeartbeat(ctx, soul, core.HeartbeatSuccess, "", source)
}

func newAgentTestServer(t *testing.T, agent *core.AgentConfig) (*RESTServer, *fakeAgentRecorder, *core.Soul) {
	t.Helper()
	store := newMockStorage()
	server := newTestServerWithStorage(store)
	soul := &core.Soul{ID: "host-1", WorkspaceID: "default", Name: "web-01", Type: core.CheckHeartbeat,
		Weight: core.Duration{Duration: 15 * time.Second}, Enabled: true, CreatedAt: time.Now(), Agent: agent}
	soul.ApplyDefaults()
	store.souls[soul.ID] = soul
	rec := &fakeAgentRecorder{}
	server.SetHeartbeat(rec, func(context.Context) ([]*core.Soul, error) {
		return []*core.Soul{soul}, nil
	})
	return server, rec, soul
}

const goodSample = `{"hostname":"web-01","cpu_percent":42.5,"load1":0.4,"memory_used":4,"memory_total":8,` +
	`"swap_used":0,"swap_total":0,"disks":[{"mount":"/","used":50,"total":100}],"future_field":1}`

func TestAgentPushRecordsSampleAndPing(t *testing.T) {
	server, rec, soul := newAgentTestServer(t, &core.AgentConfig{})
	w := serve(server, "POST", "/api/v1/agent/"+soul.Heartbeat.Token, []byte(goodSample), map[string]string{"Content-Type": "application/json"})
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != "OK" {
		t.Fatalf("push: %d %q", w.Code, w.Body.String())
	}
	if len(rec.samples) != 1 || rec.samples[0].sample.Hostname != "web-01" || rec.samples[0].sample.CPUPercent != 42.5 {
		t.Fatalf("sample not recorded: %+v", rec.samples)
	}
	if rec.samples[0].source != "198.51.100.7" {
		t.Errorf("source = %q", rec.samples[0].source)
	}
	if len(rec.recorded()) != 1 || rec.recorded()[0].event != core.HeartbeatSuccess {
		t.Fatalf("a sample must count as a success ping: %+v", rec.recorded())
	}
}

func TestAgentPushRejections(t *testing.T) {
	server, rec, soul := newAgentTestServer(t, &core.AgentConfig{})
	token := soul.Heartbeat.Token

	for _, tc := range []struct {
		name, path, body string
		want             int
	}{
		{"unknown token", "/api/v1/agent/" + strings.Repeat("a", 43), goodSample, http.StatusNotFound},
		{"not json", "/api/v1/agent/" + token, "cpu=1", http.StatusBadRequest},
		{"out of range", "/api/v1/agent/" + token, `{"cpu_percent":150}`, http.StatusBadRequest},
		{"used over total", "/api/v1/agent/" + token, `{"memory_used":9,"memory_total":8}`, http.StatusBadRequest},
		{"too large", "/api/v1/agent/" + token, `{"hostname":"` + strings.Repeat("a", core.MaxAgentSampleBytes) + `"}`, http.StatusRequestEntityTooLarge},
	} {
		if w := serve(server, "POST", tc.path, []byte(tc.body), nil); w.Code != tc.want {
			t.Errorf("%s: got %d (%s), want %d", tc.name, w.Code, strings.TrimSpace(w.Body.String()), tc.want)
		}
	}
	if len(rec.samples) != 0 || len(rec.recorded()) != 0 {
		t.Fatalf("rejected pushes must record nothing: %d samples, %d pings", len(rec.samples), len(rec.recorded()))
	}
}

func TestAgentPushNeedsAnAgentSoul(t *testing.T) {
	server, rec, soul := newAgentTestServer(t, nil)
	w := serve(server, "POST", "/api/v1/agent/"+soul.Heartbeat.Token, []byte(goodSample), nil)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not a host agent") {
		t.Fatalf("plain heartbeat soul: %d %q", w.Code, w.Body.String())
	}
	if len(rec.samples) != 0 {
		t.Fatal("no sample may be stored for a non-agent soul")
	}
}

func TestAgentPushIsRateLimitedPerToken(t *testing.T) {
	server, _, soul := newAgentTestServer(t, &core.AgentConfig{})
	var last int
	for i := 0; i <= heartbeatTokenRateLimit; i++ {
		last = serve(server, "POST", "/api/v1/agent/"+soul.Heartbeat.Token, []byte(goodSample), nil).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("request %d should be limited, got %d", heartbeatTokenRateLimit+1, last)
	}
}

func TestAgentTokenIsRedactedFromRequestLogs(t *testing.T) {
	server, _, soul := newAgentTestServer(t, &core.AgentConfig{})
	_ = server
	req, _ := http.NewRequest("POST", "/api/v1/agent/"+soul.Heartbeat.Token, nil)
	if got := redactHeartbeatRequest(req).URL.Path; strings.Contains(got, soul.Heartbeat.Token) || !strings.HasPrefix(got, agentPushPrefix) {
		t.Fatalf("agent token leaked into logs: %q", got)
	}
}

func TestSoulResponseCarriesAgentThresholds(t *testing.T) {
	soul := &core.Soul{ID: "h", WorkspaceID: "default", Name: "n", Type: core.CheckHeartbeat,
		Agent: &core.AgentConfig{Disk: core.AgentThreshold{Warn: 80, Crit: 95}}}
	soul.ApplyDefaults()
	out, err := json.Marshal(redactedSoulMonitorResponse(soul, "alive", nil, 0))
	if err != nil || !strings.Contains(string(out), `"agent":{"disk_percent":{"warn":80,"crit":95}}`) {
		t.Fatalf("thresholds missing from the soul view: %s (%v)", out, err)
	}
	if strings.Contains(string(out), soul.Heartbeat.Token) {
		t.Fatal("token must stay redacted")
	}
}
