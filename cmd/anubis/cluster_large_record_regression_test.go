package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/probe"
)

// A dashboard of some 400 kB fitted into the leader's log but not into a
// follower's. No follower could store it or anything after it, so the cluster
// accepted no further change. A dashboard too large for the leader was
// answered with "internal server error".
func TestClusterLargeRecords(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a three-node cluster")
	}
	const email, password = "admin@example.com", "ClusterPass1234!"
	t.Setenv("ANUBIS_DATA_DIR", "")
	restore := newProbeRegistry
	t.Cleanup(func() { newProbeRegistry = restore })
	newProbeRegistry = probe.NewCheckerRegistry

	ids, addrs, ports := make([]string, 3), make([]string, 3), make([]int, 3)
	for i := range ids {
		ids[i], addrs[i], ports[i] = fmt.Sprintf("jackal-%d", i), fmt.Sprintf("127.0.0.1:%d", freeLoopbackPort(t)), freeLoopbackPort(t)
	}
	nodes := make([]*clusterTestNode, 3)
	for i := range nodes {
		config := writeClusterNodeConfig(t, i, ids, addrs, ports[i], email, password, "hash")
		// The shared config elects after 200 ms. Under the race detector it takes
		// longer than that to encode a record of this size, so use the defaults.
		data, err := os.ReadFile(config)
		if err != nil {
			t.Fatal(err)
		}
		for from, to := range map[string]string{`"election_timeout": "200ms"`: `"election_timeout": "1s"`, `"heartbeat_timeout": "100ms"`: `"heartbeat_timeout": "300ms"`} {
			if !bytes.Contains(data, []byte(from)) {
				t.Fatalf("%s not found in the test config", from)
			}
			data = bytes.Replace(data, []byte(from), []byte(to), 1)
		}
		if err := os.WriteFile(config, data, 0o600); err != nil {
			t.Fatal(err)
		}
		nodes[i] = bootClusterNode(t, ids[i], config, ports[i])
	}
	defer func() {
		for _, n := range nodes {
			n.stop(t)
		}
	}()
	leader := waitForClusterLeader(t, nodes, 15*time.Second)
	follower := nodes[0]
	if follower == leader {
		follower = nodes[1]
	}

	clients := map[*clusterTestNode]*http.Client{}
	for _, node := range []*clusterTestNode{leader, follower} {
		clients[node], _ = loginAsAdmin(t, node.baseURL, email, password)
	}
	save := func(node *clusterTestNode, size int) (int, string) {
		client := clients[node]
		body, _ := json.Marshal(map[string]any{"name": fmt.Sprintf("size-%d", size), "description": strings.Repeat("x", size), "widgets": []any{}, "refresh_sec": 60})
		resp, err := client.Post(node.baseURL+"/api/v1/dashboards", "application/json", bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		answer, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(answer[:min(len(answer), 200)])
	}
	for _, node := range []*clusterTestNode{leader, follower} {
		if code, answer := save(node, 800_000); code != http.StatusRequestEntityTooLarge || !strings.Contains(answer, "too large") {
			t.Errorf("a dashboard over the limit through %s: %d %s", node.id, code, answer)
		}
	}
	for _, size := range []int{300_000, 350_000, 400_000, 430_000, 10} {
		if code, answer := save(leader, size); code != http.StatusCreated {
			t.Fatalf("a dashboard of %d bytes: %d %s", size, code, answer)
		}
	}
	waitFor(t, 15*time.Second, "every node to have all dashboards", func() bool {
		for _, n := range nodes {
			if keys, err := n.deps.Store.List("default/dashboards/"); err != nil || len(keys) != 5 {
				return false
			}
		}
		return true
	})
}
