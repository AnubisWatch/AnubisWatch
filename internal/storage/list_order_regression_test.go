package storage

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// These lists came in a new random order on each call, so status pages,
// maintenance windows and dashboards changed places whenever a page was
// loaded again.
func TestListsKeepTheirOrder(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	var want []string
	for i := range 12 {
		id := fmt.Sprintf("id%02d", i)
		want = append(want, id)
		for _, err := range []error{
			db.SaveStatusPage(&core.StatusPage{ID: id, WorkspaceID: "default", Name: id, Slug: id}),
			db.SaveMaintenanceWindow(&core.MaintenanceWindow{ID: id, WorkspaceID: "default", Name: id}),
			db.SaveDashboard(&core.CustomDashboard{ID: id, WorkspaceID: "default", Name: id}),
			db.SaveWorkspace(ctx, &core.Workspace{ID: id, Name: id}),
			db.SaveAlertChannel(&core.AlertChannel{ID: id, WorkspaceID: "default", Name: id}),
			db.SaveAlertRule(&core.AlertRule{ID: id, WorkspaceID: "default", Name: id}),
		} {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, list := range map[string]func() ([]string, error){
		"status pages": func() ([]string, error) {
			l, err := db.ListStatusPages()
			return idsOf(l, func(v *core.StatusPage) string { return v.ID }), err
		},
		"maintenance windows": func() ([]string, error) {
			l, err := db.ListMaintenanceWindows()
			return idsOf(l, func(v *core.MaintenanceWindow) string { return v.ID }), err
		},
		"dashboards": func() ([]string, error) {
			l, err := db.ListDashboards()
			return idsOf(l, func(v *core.CustomDashboard) string { return v.ID }), err
		},
		"workspaces": func() ([]string, error) {
			l, err := db.ListWorkspaces(ctx)
			return idsOf(l, func(v *core.Workspace) string { return v.ID }), err
		},
		"channels": func() ([]string, error) {
			l, err := db.ListAlertChannels("default")
			return idsOf(l, func(v *core.AlertChannel) string { return v.ID }), err
		},
		"rules": func() ([]string, error) {
			l, err := db.ListAlertRules("default")
			return idsOf(l, func(v *core.AlertRule) string { return v.ID }), err
		},
	} {
		for range 3 {
			got, err := list()
			if err != nil {
				t.Fatal(name, err)
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s\nEXPECTED: %v\nACTUAL:   %v", name, want, got)
				break
			}
		}
	}
	control, err := db.ListSouls(ctx, "default", 0, 0)
	if err != nil || len(control) != 0 {
		t.Errorf("control: %d monitors, %v", len(control), err)
	}
}

func idsOf[T any](list []T, id func(T) string) []string {
	var ids []string
	for _, v := range list {
		ids = append(ids, id(v))
	}
	return ids
}
