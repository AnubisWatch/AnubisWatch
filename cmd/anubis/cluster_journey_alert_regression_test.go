package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A failing journey alerts once for its outage, also when the node that runs
// it stops and another one takes it over, and its recovery is told once by the
// new node, which never saw the outage begin.
func TestClusterJourneyAlertsOnceAcrossTakeover(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a three-node cluster")
	}
	const (
		email    = "admin@example.com"
		password = "ClusterPass1234!"
	)
	t.Setenv("ANUBIS_DATA_DIR", "")

	sent := newNotificationLog()
	hook := httptest.NewServer(http.HandlerFunc(sent.handle))
	defer hook.Close()
	var broken atomic.Bool
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if broken.Load() {
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer shop.Close()

	ids, raft, ports := make([]string, 3), make([]string, 3), make([]int, 3)
	for i := range ids {
		ids[i] = fmt.Sprintf("jackal-%d", i)
		raft[i] = fmt.Sprintf("127.0.0.1:%d", freeLoopbackPort(t))
		ports[i] = freeLoopbackPort(t)
	}
	nodes := make([]*clusterTestNode, 3)
	for i := range nodes {
		nodes[i] = bootClusterNode(t, ids[i], writeClusterNodeConfig(t, i, ids, raft, ports[i], email, password, "hash"), ports[i])
	}
	defer func() {
		for _, node := range nodes {
			node.stop(t)
		}
	}()
	leader := waitForClusterLeader(t, nodes, 15*time.Second)
	client, _ := loginAsAdmin(t, leader.baseURL, email, password)

	channel := postJSON(t, client, leader.baseURL+"/api/v1/channels", map[string]any{
		"name": "hook", "type": "webhook", "enabled": true, "config": map[string]any{"url": hook.URL},
	})
	postJSON(t, client, leader.baseURL+"/api/v1/rules", map[string]any{
		"name": "down", "enabled": true, "auto_resolve": true, "channels": []string{channel}, "cooldown": "1h",
		"conditions": []map[string]any{{"type": "consecutive_failures", "threshold": 2}},
	})
	journey := postJSON(t, client, leader.baseURL+"/api/v1/journeys", map[string]any{
		"name": "Sign in", "enabled": true, "weight": "1s", "timeout": "1s",
		"steps": []map[string]any{{"name": "Open", "type": "http", "target": shop.URL, "timeout": "1s"}},
	})
	runs := func(on []*clusterTestNode) *clusterTestNode {
		for _, node := range on {
			for _, id := range node.deps.JourneyExecutor.Running() {
				if id == journey {
					return node
				}
			}
		}
		return nil
	}
	waitFor(t, 10*time.Second, "the journey to be scheduled", func() bool { return runs(nodes) != nil })
	broken.Store(true)
	waitFor(t, 15*time.Second, "the outage to be notified", func() bool { return sent.count() > 0 })

	owner := runs(nodes)
	owner.stop(t)
	survivors := make([]*clusterTestNode, 0, 2)
	for _, node := range nodes {
		if node != owner {
			survivors = append(survivors, node)
		}
	}
	waitFor(t, 30*time.Second, "another node to run the journey", func() bool { return runs(survivors) != nil })
	successor := runs(survivors)
	waitFor(t, 20*time.Second, "the new owner to see it fail three times", func() bool {
		stored, err := successor.deps.Store.QueryJourneyRuns(context.Background(), "default", journey, 0)
		n := 0
		for _, run := range stored {
			if run.JackalID == successor.id && run.Status == "dead" {
				n++
			}
		}
		return err == nil && n >= 3
	})
	time.Sleep(300 * time.Millisecond) // let a would-be duplicate dispatch
	if n := sent.count(); n != 1 {
		t.Fatalf("one outage notified %d times across the takeover: %v", n, sent.messages())
	}

	broken.Store(false)
	waitFor(t, 15*time.Second, "the recovery to be notified", func() bool { return sent.messages()["The step passed"] > 0 })
	time.Sleep(1500 * time.Millisecond)
	if got := sent.messages(); got["The step passed"] != 1 || sent.count() != 2 {
		t.Fatalf("notifications = %v, want one outage and one recovery", got)
	}
}
