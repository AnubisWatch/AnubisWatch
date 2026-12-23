package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Regression: the soul list always reported pagination.total 0.
func TestListSoulsReportsTotal(t *testing.T) {
	store := newMockStorage()
	for i := 0; i < 7; i++ {
		soul := &core.Soul{ID: fmt.Sprintf("s%d", i), Name: "s", WorkspaceID: "default"}
		if err := store.SaveSoul(context.Background(), soul); err != nil {
			t.Fatal(err)
		}
	}
	server := newTestServerWithStorage(store)
	for _, query := range []string{"", "?limit=3", "?limit=3&offset=6", "?offset=50"} {
		rec := callHandler(t, server.handleListSouls, http.MethodGet, "/api/v1/souls"+query, "default", nil)
		var body struct {
			Pagination Pagination `json:"pagination"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if body.Pagination.Total != 7 {
			t.Errorf("%q: total %d, want 7", query, body.Pagination.Total)
		}
	}
}

type unreadyClusterManager struct {
	*mockClusterManager
	problem string
}

func (m *unreadyClusterManager) GetStatus() *ClusterStatus {
	return &ClusterStatus{IsClustered: true, State: "follower"}
}
func (m *unreadyClusterManager) ReadinessProblem() string { return m.problem }

func TestReadyFollowsClusterReadiness(t *testing.T) {
	for problem, want := range map[string]int{"": http.StatusOK, "waiting to join the cluster": http.StatusServiceUnavailable} {
		server := newTestServerWithStorage(newMockStorage())
		server.cluster = &unreadyClusterManager{mockClusterManager: &mockClusterManager{}, problem: problem}
		if rec := callHandler(t, server.handleReady, http.MethodGet, "/ready", "", nil); rec.Code != want {
			t.Errorf("%q: %d, want %d: %s", problem, rec.Code, want, rec.Body)
		}
	}
}
