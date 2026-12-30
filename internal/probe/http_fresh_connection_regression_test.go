package probe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A connection left over from the last check says nothing about whether the
// service still accepts new ones: a server whose listener was gone, or whose
// new certificate had expired, stayed up as long as the old connection lived.
func TestHTTPEveryCheckOpensItsOwnConnection(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start func(http.Handler) *httptest.Server
	}{{"http", httptest.NewServer}, {"https", httptest.NewTLSServer}} {
		t.Run(tc.name, func(t *testing.T) {
			server := tc.start(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) }))
			defer server.Close()
			checker := NewHTTPChecker()
			soul := &core.Soul{ID: "s", Name: "s", Type: core.CheckHTTP, Target: server.URL, Timeout: core.Duration{Duration: 3 * time.Second},
				HTTP: &core.HTTPConfig{Method: "GET", ValidStatus: []int{200}, InsecureSkipVerify: true}}
			judge := func() *core.Judgment {
				j, err := checker.Judge(context.Background(), soul)
				if err != nil {
					t.Fatal(err)
				}
				return j
			}
			if j := judge(); j.Status != core.SoulAlive { // control
				t.Fatalf("running server = %s (%s)", j.Status, j.Message)
			}
			_ = server.Listener.Close() // established connections live on
			if j := judge(); j.Status != core.SoulDead {
				t.Errorf("a server that accepts no connections = %s (%s), want dead", j.Status, j.Message)
			}
		})
	}
}
