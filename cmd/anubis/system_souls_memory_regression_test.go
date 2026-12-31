package main

import (
	"bytes"
	"context"
	"fmt"
	"runtime"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// Commands that work on the stopped server's data copied the whole store, check results
// included, to find the monitors.
func TestSystemSoulsDoesNotReadTheHistory(t *testing.T) {
	for _, engine := range []string{core.StorageEngineFeather, core.StorageEngineSQLite} {
		t.Run(engine, func(t *testing.T) {
			t.Setenv(storage.StorageEngineEnv, engine)
			systemSoulsWithoutHistory(t)
		})
	}
}

func systemSoulsWithoutHistory(t *testing.T) {
	store := openTestStore(t, t.TempDir())
	ctx := context.Background()
	if err := store.SaveSoul(ctx, &core.Soul{ID: "shop", WorkspaceID: "default", Name: "Shop", Type: core.CheckHTTP}); err != nil {
		t.Fatal(err)
	}
	for i := range 50 {
		if err := store.Put(fmt.Sprintf("default/judgments/shop/%d", i), bytes.Repeat([]byte("x"), 200_000)); err != nil {
			t.Fatal(err)
		}
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	souls, err := systemSouls(ctx, store)
	runtime.ReadMemStats(&after)
	if err != nil || len(souls) != 1 || souls[0].ID != "shop" {
		t.Errorf("control: %d monitors, %v", len(souls), err)
	}
	if used := after.TotalAlloc - before.TotalAlloc; used > 1<<20 {
		t.Errorf("EXPECTED: under 1 MB for one monitor ACTUAL: %d MB", used>>20)
	}
}
