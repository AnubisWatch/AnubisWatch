package storage

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRebuildIndexesSkipsDeletedTombstones(t *testing.T) {
	dir := t.TempDir()
	db, err := NewEngine(core.StorageConfig{Path: dir}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	ctxA := core.ContextWithWorkspaceID(context.Background(), "ws-a")
	ctxZ := core.ContextWithWorkspaceID(context.Background(), "ws-z")
	if err := db.SaveSoul(ctxA, &core.Soul{ID: "shared-id", Name: "Live", WorkspaceID: "ws-a", Type: core.CheckHTTP, Target: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveSoul(ctxZ, &core.Soul{ID: "shared-id", Name: "Deleted", WorkspaceID: "ws-z", Type: core.CheckHTTP, Target: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Delete("ws-z/souls/shared-id"); err != nil {
		t.Fatal(err)
	}

	db.RebuildIndexes()

	got, err := db.GetSoulNoCtx("shared-id")
	if err != nil || got == nil || got.WorkspaceID != "ws-a" {
		t.Fatalf("GetSoulNoCtx = %v, %v; want live soul in ws-a", got, err)
	}
	for _, ws := range db.ListWorkspaceIDs() {
		if ws == "ws-z" {
			t.Fatalf("deleted workspace ws-z resurrected in ListWorkspaceIDs: %v", db.ListWorkspaceIDs())
		}
	}
}
