package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestMCPNilDependenciesAndRequestID(t *testing.T) {
	store := newMockStorage()
	store.SaveSoul(nil, &core.Soul{ID: "s1", WorkspaceID: "default", Name: "S1"})
	mcp := NewMCPServer(store, nil, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ctx := core.ContextWithWorkspaceID(context.Background(), "default")

	if _, err := mcp.handleForceCheck(ctx, json.RawMessage(`{"soul_id":"s1"}`)); err == nil {
		t.Fatal("expected error from handleForceCheck with nil probe")
	}
	if _, err := mcp.handleAcknowledgeIncident(ctx, json.RawMessage(`{"incident_id":"i1"}`)); err == nil {
		t.Fatal("expected error from handleAcknowledgeIncident with nil alert")
	}

	rid1 := generateRequestID()
	rid2 := generateRequestID()
	if strings.HasSuffix(rid1, "-") {
		t.Fatalf("generateRequestID truncated at hyphen: %q", rid1)
	}
	if rid1 == rid2 {
		t.Fatalf("expected unique request IDs, both were %q", rid1)
	}
}
