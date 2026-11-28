package agent

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const testToken = "abcdefghijklmnopqrstuvwxyzABCDEF0123456789_-"

func TestPushURL(t *testing.T) {
	u, err := PushURL(" https://anubis.example.com/ ", testToken)
	if err != nil || u != "https://anubis.example.com/api/v1/agent/"+testToken {
		t.Fatalf("url = %q, %v", u, err)
	}
	if u, _ := PushURL("http://10.0.0.5:8080/base?x=1#f", testToken); u != "http://10.0.0.5:8080/base/api/v1/agent/"+testToken {
		t.Fatalf("path prefix and query handling: %q", u)
	}
	for name, tc := range map[string][2]string{
		"no scheme":   {"anubis.example.com", testToken},
		"ftp":         {"ftp://x", testToken},
		"credentials": {"https://u:p@x.example", testToken},
		"short token": {"https://x.example", "short"},
		"bad token":   {"https://x.example", strings.Repeat("a/", 20)},
	} {
		if _, err := PushURL(tc[0], tc[1]); err == nil {
			t.Errorf("%s must be rejected", name)
		}
	}
}

func TestPushSendsSampleAndHidesTokenInErrors(t *testing.T) {
	var got core.AgentSample
	var path, ua string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path, ua = r.URL.Path, r.UserAgent()
		_ = json.NewDecoder(r.Body).Decode(&got)
		io.WriteString(w, "OK\n")
	}))
	ep, _ := PushURL(srv.URL, testToken)
	err := Push(context.Background(), srv.Client(), ep, core.AgentSample{Hostname: "h", CPUPercent: 12, Version: "v1"})
	if err != nil || got.Hostname != "h" || got.CPUPercent != 12 || path != "/api/v1/agent/"+testToken || ua != "anubis-agent/v1" {
		t.Fatalf("push: %v %+v %q %q", err, got, path, ua)
	}
	srv.Close()
	err = Push(context.Background(), http.DefaultClient, ep, core.AgentSample{})
	if err == nil || strings.Contains(err.Error(), testToken) {
		t.Fatalf("a failed push must not leak the token: %v", err)
	}
}

func TestPushErrorsCarryStatusAndRetryAfter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("c") {
		case "429":
			w.Header().Set("Retry-After", "42")
			http.Error(w, "rate limited", 429)
		default:
			http.Error(w, "not found", 404)
		}
	}))
	defer srv.Close()
	var pe *PushError
	if err := Push(context.Background(), srv.Client(), srv.URL+"?c=429", core.AgentSample{}); !errors.As(err, &pe) || pe.Status != 429 || pe.Retry != 42*time.Second || pe.Permanent() {
		t.Fatalf("429 = %+v", pe)
	}
	if err := Push(context.Background(), srv.Client(), srv.URL, core.AgentSample{}); !errors.As(err, &pe) || !pe.Permanent() {
		t.Fatalf("404 must be permanent: %+v", pe)
	}
}

type scriptedSampler struct {
	mu    sync.Mutex
	calls int
	failN int // first failN samples fail
}

func (s *scriptedSampler) Sample() (core.AgentSample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.calls <= s.failN {
		return core.AgentSample{}, errors.New("proc unreadable")
	}
	return core.AgentSample{Hostname: "h"}, nil
}

func TestRunKeepsGoingAndBacksOff(t *testing.T) {
	var mu sync.Mutex
	var statuses = []int{500, 500, 500, 200, 200}
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		code := statuses[min(hits, len(statuses)-1)]
		hits++
		mu.Unlock()
		w.WriteHeader(code)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	var waits []time.Duration
	var logs []string
	Run(ctx, Options{
		Endpoint: srv.URL, Interval: 10 * time.Second, Client: srv.Client(),
		Sampler: &scriptedSampler{failN: 1},
		Logf:    func(f string, a ...any) { logs = append(logs, f) },
		Sleep: func(_ context.Context, d time.Duration) {
			waits = append(waits, d)
			if len(waits) == 6 {
				cancel()
			}
		},
	})
	// sample fails -> 10s; 3 pushes fail -> 10s (first backoff = base), 20s, 40s; ok -> 10s; ok -> 10s.
	want := []time.Duration{10, 10, 20, 40, 10, 10}
	for i, w := range want {
		if i >= len(waits) || waits[i] != w*time.Second {
			t.Fatalf("waits = %v, want %v seconds", waits, want)
		}
	}
	joined := strings.Join(logs, "|")
	if !strings.Contains(joined, "sample failed") || !strings.Contains(joined, "recovered") {
		t.Fatalf("logs = %v", logs)
	}
}

func TestRunHonoursRetryAfterAndMaxBackoff(t *testing.T) {
	if got := backoff(time.Minute, 10); got != maxBackoff {
		t.Fatalf("backoff must cap at %s, got %s", maxBackoff, got)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "90")
		http.Error(w, "slow down", 429)
	}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	var waited time.Duration
	Run(ctx, Options{Endpoint: srv.URL, Interval: 10 * time.Second, Client: srv.Client(), Sampler: &scriptedSampler{},
		Sleep: func(_ context.Context, d time.Duration) { waited = d; cancel() }})
	if waited != 90*time.Second {
		t.Fatalf("Retry-After must win over the interval: %s", waited)
	}
}
