package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// logout reported success although the server was down or refused, while the
// session stayed valid there for up to a day.
func TestLogoutReportsASessionTheServerDidNotEnd(t *testing.T) {
	for _, tc := range []struct {
		name  string
		code  int
		ended bool
	}{
		{"ended (control)", http.StatusOK, true},
		{"server unavailable", http.StatusServiceUnavailable, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(tc.code) }))
			defer srv.Close()
			u, _ := url.Parse(srv.URL)
			t.Setenv("ANUBIS_HOST", u.Hostname())
			t.Setenv("ANUBIS_PORT", u.Port())
			path := filepath.Join(t.TempDir(), "token")
			t.Setenv("ANUBIS_TOKEN_FILE", path)
			if err := os.WriteFile(path, []byte("made-up-token\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			out := captureStdoutInit(logoutCommand)
			if got := strings.Contains(out, "✓ Logged out\n"); got != tc.ended {
				t.Errorf("server answered %d, logout prints %q", tc.code, out)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Errorf("control: the token file is still there: %v", err)
			}
		})
	}
}
