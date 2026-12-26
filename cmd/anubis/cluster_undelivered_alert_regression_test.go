package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// A channel is down while a monitor fails, and the node that noticed stops.
// The node that takes over must still tell the outage once the channel is
// back, and the recovery after it; every node shows the channel's trouble.
func TestClusterDeliversUndeliveredAlertsAfterTakeover(t *testing.T) {
	if testing.Short() {
		t.Skip("boots a three-node cluster")
	}
	const (
		email    = "admin@example.com"
		password = "ClusterPass1234!"
	)
	t.Setenv("ANUBIS_DATA_DIR", "")

	sent := newNotificationLog()
	var refuse atomic.Bool
	var refused atomic.Int64
	refuse.Store(true)
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if refuse.Load() {
			refused.Add(1)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		sent.handle(w, r)
	}))
	defer hook.Close()
	var healthy atomic.Bool
	shop := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if !healthy.Load() {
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
	// The rule fires once, on the change of status: nothing but the kept
	// notification can tell the outage later.
	postJSON(t, client, leader.baseURL+"/api/v1/rules", map[string]any{
		"name": "down", "enabled": true, "auto_resolve": true, "channels": []string{channel}, "cooldown": "1h",
		"conditions": []map[string]any{{"type": "status_change", "from": "alive", "to": "dead"}},
	})
	healthy.Store(true)
	soul := postJSON(t, client, leader.baseURL+"/api/v1/souls", map[string]any{
		"name": "shop", "type": "http", "target": shop.URL, "enabled": true, "weight": "1s", "timeout": "1s",
		"http": map[string]any{"method": "GET", "valid_status": []int{200}},
	})
	owns := func(on []*clusterTestNode) *clusterTestNode {
		for _, node := range on {
			if node.deps.ClusterWork.sendsAlertsFor(soul) && node.deps.ClusterWork.Owns(soul) {
				return node
			}
		}
		return nil
	}
	waitFor(t, 15*time.Second, "the monitor to be owned", func() bool { return owns(nodes) != nil })
	time.Sleep(2500 * time.Millisecond) // a few healthy checks
	healthy.Store(false)
	waitFor(t, 15*time.Second, "the channel to refuse the outage", func() bool { return refused.Load() > 0 })

	// Every node knows, also those that never talked to the channel.
	waitFor(t, 15*time.Second, "every node to show the failing channel", func() bool {
		for _, node := range nodes {
			state, ok := node.deps.AlertManager.ChannelDeliveries("default")[channel]
			if !ok || state.Pending != 1 || state.FailingSince == nil || state.LastError != "answered with HTTP 503" {
				return false
			}
		}
		return true
	})
	resp, err := client.Get(leader.baseURL + "/api/v1/channels")
	if err != nil {
		t.Fatal(err)
	}
	var list struct {
		Data []struct {
			Delivery *struct {
				Pending   int    `json:"pending"`
				LastError string `json:"last_error"`
			} `json:"delivery"`
		} `json:"data"`
	}
	err = json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if err != nil || len(list.Data) != 1 || list.Data[0].Delivery == nil || list.Data[0].Delivery.Pending != 1 {
		t.Fatalf("channel list = %+v, %v; want one pending notification", list, err)
	}

	owner := owns(nodes)
	owner.stop(t)
	survivors := make([]*clusterTestNode, 0, 2)
	for _, node := range nodes {
		if node != owner {
			survivors = append(survivors, node)
		}
	}
	waitFor(t, 30*time.Second, "another node to take over", func() bool { return owns(survivors) != nil })
	refuse.Store(false)
	waitFor(t, 45*time.Second, "the outage to be told", func() bool { return sent.count() == 1 })
	healthy.Store(true)
	waitFor(t, 20*time.Second, "the recovery to be told", func() bool { return sent.count() == 2 })
	time.Sleep(2500 * time.Millisecond) // let a would-be duplicate arrive
	if sent.count() != 2 {
		t.Fatalf("notifications = %v, want one outage and one recovery", sent.messages())
	}
	waitFor(t, 10*time.Second, "nothing to be pending", func() bool {
		for _, node := range survivors {
			if len(node.deps.AlertManager.ChannelDeliveries("default")) != 0 {
				return false
			}
		}
		return true
	})
}
