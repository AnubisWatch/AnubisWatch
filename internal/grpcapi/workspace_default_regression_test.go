package grpcapi

import (
	"context"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/AnubisWatch/anubiswatch/internal/api"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	v1 "github.com/AnubisWatch/anubiswatch/internal/grpcapi/v1"
)

type wsCheckingStore struct {
	*mockGRPCStore
}

func (w *wsCheckingStore) ListSoulsNoCtx(ws string, _, _ int) ([]*core.Soul, error) {
	var out []*core.Soul
	for _, s := range w.souls {
		if s.WorkspaceID == ws {
			out = append(out, s)
		}
	}
	return out, nil
}

func (w *wsCheckingStore) GetChannelNoCtx(id, ws string) (*core.AlertChannel, error) {
	if c := w.channels[id]; c != nil && c.WorkspaceID == ws {
		return c, nil
	}
	return nil, nil
}

func (w *wsCheckingStore) GetRuleNoCtx(id, ws string) (*core.AlertRule, error) {
	if r := w.rules[id]; r != nil && r.WorkspaceID == ws {
		return r, nil
	}
	return nil, nil
}

func TestEmptyUserWorkspaceDefaultsToDefault(t *testing.T) {
	store := &wsCheckingStore{mockGRPCStore: newMockGRPCStore()}
	srv := NewServer(":0", store, nil, nil, nil, nil, false)

	store.souls["soul-default"] = &core.Soul{
		ID: "soul-default", Name: "api", Type: core.CheckHTTP, Target: "https://example.com",
		WorkspaceID: "default", Enabled: true,
	}
	store.souls["soul-other"] = &core.Soul{
		ID: "soul-other", Name: "other", Type: core.CheckHTTP, Target: "https://other.example.com",
		WorkspaceID: "other", Enabled: true,
	}
	store.judgments = []*core.Judgment{
		{ID: "j-1", SoulID: "soul-default", Status: core.SoulAlive, Timestamp: time.Now()},
	}
	store.channels["ch-default"] = &core.AlertChannel{
		ID: "ch-default", Name: "hook", Type: core.ChannelWebHook, WorkspaceID: "default", Enabled: true,
		Config: map[string]any{"url": "https://example.com/hook"},
	}
	store.rules["rule-default"] = &core.AlertRule{
		ID: "rule-default", Name: "r", WorkspaceID: "default", Enabled: true,
		Conditions: []core.AlertCondition{{Type: "status_change", To: "dead"}},
		Channels:   []string{"ch-default"},
	}

	ctx := context.WithValue(context.Background(), userContextKey, &api.User{
		ID: "u-empty-ws", Role: "admin", Workspace: "",
	})

	if _, err := srv.GetSoul(ctx, &v1.GetSoulRequest{Id: "soul-default"}); err != nil {
		t.Fatalf("GetSoul(default) failed for empty workspace: %v", err)
	}
	if _, err := srv.GetSoul(ctx, &v1.GetSoulRequest{Id: "soul-other"}); status.Code(err) != codes.PermissionDenied {
		t.Fatalf("GetSoul(other) err=%v, want PermissionDenied", err)
	}
	if resp, err := srv.ListJudgments(ctx, &v1.ListJudgmentsRequest{}); err != nil || len(resp.GetJudgments()) != 1 {
		t.Fatalf("ListJudgments failed for empty workspace: count=%d err=%v", len(resp.GetJudgments()), err)
	}
	if _, err := srv.GetChannel(ctx, &v1.GetChannelRequest{Id: "ch-default"}); err != nil {
		t.Fatalf("GetChannel(default) failed for empty workspace: %v", err)
	}
	if _, err := srv.GetRule(ctx, &v1.GetRuleRequest{Id: "rule-default"}); err != nil {
		t.Fatalf("GetRule(default) failed for empty workspace: %v", err)
	}
	updatedName := "renamed"
	if _, err := srv.UpdateSoul(ctx, &v1.UpdateSoulRequest{Id: "soul-default", Name: &updatedName}); err != nil {
		t.Fatalf("UpdateSoul(default) failed for empty workspace: %v", err)
	}
	if _, err := srv.UpdateRule(ctx, &v1.UpdateRuleRequest{Id: "rule-default", Name: &updatedName}); err != nil {
		t.Fatalf("UpdateRule(default) failed for empty workspace: %v", err)
	}
	if _, err := srv.DeleteSoul(ctx, &v1.DeleteSoulRequest{Id: "soul-default"}); err != nil {
		t.Fatalf("DeleteSoul(default) failed for empty workspace: %v", err)
	}
}
