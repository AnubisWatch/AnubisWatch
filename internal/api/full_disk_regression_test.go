package api

import (
	"net/http"
	"net/http/httptest"
	"syscall"
	"testing"
)

type fullDiskCluster struct {
	mockClusterManager
	err error
}

func (c *fullDiskCluster) StoreFailure() error { return c.err }

// A change through a cluster server with a full disk waited until it timed out,
// although the other servers had saved it.
func TestChangeIsRefusedOnAFullClusterServer(t *testing.T) {
	cluster := &fullDiskCluster{}
	s := &RESTServer{cluster: cluster, logger: newTestLogger()}
	handler := s.fullDiskMiddleware(func(ctx *Context) error { ctx.Response.WriteHeader(http.StatusOK); return nil })
	status := func(method, path string) int {
		w := httptest.NewRecorder()
		_ = handler(&Context{Request: httptest.NewRequest(method, path, nil), Response: w})
		return w.Code
	}
	if got := status("POST", "/api/v1/souls"); got != http.StatusOK {
		t.Fatalf("with space: %d", got)
	}
	cluster.err = syscall.ENOSPC
	for _, c := range []struct {
		method, path string
		want         int
	}{
		{"POST", "/api/v1/souls", http.StatusInsufficientStorage},
		{"DELETE", "/api/v1/souls/a", http.StatusInsufficientStorage},
		{"GET", "/api/v1/souls", http.StatusOK},
		{"POST", "/api/v1/heartbeat/token", http.StatusOK},
	} {
		if got := status(c.method, c.path); got != c.want {
			t.Errorf("%s %s: %d, want %d", c.method, c.path, got, c.want)
		}
	}
}
