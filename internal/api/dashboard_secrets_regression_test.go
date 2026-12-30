package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The table widget returned whole monitors, with the request headers that the
// monitor list masks: a read-only member could read their credentials.
func TestDashboardMonitorTableHoldsNoSecrets(t *testing.T) {
	store := newMockStorage()
	store.souls["s"] = &core.Soul{
		ID: "s", Name: "Shop", WorkspaceID: "default", Type: core.CheckHTTP, Target: "https://shop.example.com",
		HTTP: &core.HTTPConfig{Headers: map[string]string{"Authorization": "Bearer top-secret-key"}},
	}
	rows, err := newTestServerWithStorage(store).querySouls(core.WidgetQuery{Metric: "list"}, "default")
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(rows)
	if strings.Contains(string(data), "top-secret-key") {
		t.Fatalf("the table holds a credential: %s", data)
	}
	if !strings.Contains(string(data), `"name":"Shop"`) {
		t.Fatalf("the table does not name the monitor: %s", data)
	}
}
