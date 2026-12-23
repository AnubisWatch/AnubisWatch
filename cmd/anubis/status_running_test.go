package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Regression: `anubis status` said the server may not be running whenever it was.
func TestStatusReportsRunningServer(t *testing.T) {
	ready := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/ready":
			w.WriteHeader(ready)
			_, _ = w.Write([]byte(`{"checks":{"cluster":"unhealthy: no leader"}}`))
		case r.Header.Get("Authorization") != "Bearer good":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{}`))
		default:
			_, _ = w.Write([]byte(`{"souls":{"total":3,"healthy":2,"dead":1}}`))
		}
	}))
	defer srv.Close()

	out := captureStdoutSystem(func() { printRunningServerStatus(srv.URL, "good") })
	if !strings.Contains(out, "running at "+srv.URL) || !strings.Contains(out, "Total:     3") || !strings.Contains(out, "Dead:    1") {
		t.Errorf("output:\n%s", out)
	}
	if out := captureStdoutSystem(func() { printRunningServerStatus(srv.URL, "") }); !strings.Contains(out, "anubis login") {
		t.Errorf("no login hint:\n%s", out)
	}
	ready = http.StatusServiceUnavailable
	if out := captureStdoutSystem(func() { printRunningServerStatus(srv.URL, "good") }); !strings.Contains(out, "not ready") || !strings.Contains(out, "no leader") {
		t.Errorf("not-ready reason missing:\n%s", out)
	}
	srv.Close()
	if out := captureStdoutSystem(func() { printRunningServerStatus(srv.URL, "") }); !strings.Contains(out, "does not answer") {
		t.Errorf("output:\n%s", out)
	}
}
