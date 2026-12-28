package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestHTTPCheckerExplainsARedirect(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/old":
			http.Redirect(w, r, "/new?token=secret", http.StatusMovedPermanently)
		case "/cached":
			w.Header().Set("Location", "/new")
			w.WriteHeader(http.StatusNotModified)
		}
	}))
	defer ts.Close()

	const hint = "does not follow redirects"
	tests := []struct {
		name, path string
		follow     bool
		status     core.SoulStatus
		hint       bool
	}{
		{"not followed", "/old", false, core.SoulDead, true},
		{"followed", "/old", true, core.SoulAlive, false},
		{"304 is not a redirect", "/cached", false, core.SoulDead, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			j, err := NewHTTPChecker().Judge(context.Background(), &core.Soul{
				ID: "s", Name: "s", Type: core.CheckHTTP, Target: ts.URL + tt.path,
				Timeout: core.Duration{Duration: 5 * time.Second},
				HTTP:    &core.HTTPConfig{Method: "GET", ValidStatus: []int{200}, FollowRedirects: tt.follow},
			})
			if err != nil {
				t.Fatal(err)
			}
			if j.Status != tt.status || strings.Contains(j.Message, hint) != tt.hint {
				t.Errorf("status %s, message %q", j.Status, j.Message)
			}
			if tt.hint && !strings.Contains(j.Message, "redirects to "+ts.URL+"/new,") {
				t.Errorf("message does not name the target: %q", j.Message)
			}
			if strings.Contains(j.Message, "secret") {
				t.Errorf("message leaks the query: %q", j.Message)
			}
		})
	}
}
