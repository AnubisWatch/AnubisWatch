package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The cluster commands went on to the data directory when no server answered.
// `summon` and `banish` then reported success for a record that no server ever
// reads, and `necropolis` called this node a standalone "Pharaoh" whatever the
// cluster was. With a server it showed a number instead of the members, whose
// IDs `banish` needs.
func TestClusterCommandsNeedARunningServer(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") == "1" {
		os.Args = append([]string{"anubis"}, strings.Fields(os.Getenv("COMMAND"))...)
		main()
		return
	}
	clustered := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v1/cluster/status":
			_, _ = w.Write([]byte(`{"is_clustered":true,"node_id":"node-1","state":"leader","leader":"node-1","term":5,"peer_count":1}`))
		case "GET /api/v1/cluster/peers":
			_, _ = w.Write([]byte(`[{"id":"node-1","address":"10.0.0.1:7946","state":"leader","is_leader":true,"region":"eu","version":"v1"},{"id":"a-node-with-a-long-name","address":"10.0.0.2:7946","state":"unreachable"}]`))
		case "POST /api/v1/cluster/nodes":
			_, _ = w.Write([]byte(`{"node_id":"node-3"}`))
		}
	})
	standalone := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"is_clustered":false,"node_id":"standalone","state":"standalone"}`))
	})
	broken := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) })

	for _, tc := range []struct {
		name, command string
		server        http.Handler // nil: stopped
		token         string
		fails         bool
		want          []string
	}{
		{"summon, stopped", "summon 10.0.0.2:7946", nil, "t", true, []string{"cannot be reached"}},
		{"banish, stopped", "banish node-2", nil, "t", true, []string{"cannot be reached"}},
		{"necropolis, stopped", "necropolis", nil, "t", true, []string{"cannot be reached"}},
		{"summon, not signed in", "summon 10.0.0.2:7946", clustered, "", true, []string{"anubis login"}},
		{"necropolis, not signed in", "necropolis", clustered, "", true, []string{"anubis login"}},
		{"summon, server error", "summon 10.0.0.2:7946", broken, "t", true, []string{"HTTP 500"}},
		{"necropolis, server error", "necropolis", broken, "t", true, []string{"HTTP 500"}},
		{"necropolis, members", "necropolis", clustered, "t", false, []string{"node-1", "a-node-with-a-long-name", "10.0.0.2:7946", "unreachable"}},
		{"necropolis, standalone", "necropolis", standalone, "t", false, []string{"not part of a cluster"}},
		{"control: summon", "summon 10.0.0.3:7946", clustered, "t", false, []string{"Node 'node-3' added"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(tc.server)
			defer server.Close()
			u, _ := url.Parse(server.URL)
			if tc.server == nil {
				server.Close()
			}
			// #nosec G204 -- the test binary itself
			cmd := exec.Command(os.Args[0], "-test.run=^TestClusterCommandsNeedARunningServer$")
			cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "COMMAND="+tc.command,
				"ANUBIS_HOST="+u.Hostname(), "ANUBIS_PORT="+u.Port(), "ANUBIS_API_TOKEN="+tc.token,
				"ANUBIS_TOKEN_FILE="+t.TempDir()+"/none", "ANUBIS_DATA_DIR="+t.TempDir())
			out, err := cmd.CombinedOutput()
			if (err != nil) != tc.fails {
				t.Errorf("exit: %v, want failure %v", err, tc.fails)
			}
			for _, want := range tc.want {
				if !strings.Contains(string(out), want) {
					t.Errorf("want %q", want)
				}
			}
			if tc.fails && strings.Contains(string(out), "✓") {
				t.Error("a failure is reported as success")
			}
			if t.Failed() {
				t.Logf("output:\n%s", out)
			}
		})
	}
}
