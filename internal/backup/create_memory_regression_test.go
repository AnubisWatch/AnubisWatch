package backup

import (
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A backup of the settings alone copied every check result into memory before
// it left them out.
func TestSettingsBackupDoesNotReadTheHistory(t *testing.T) {
	for _, engine := range []string{core.StorageEngineFeather, core.StorageEngineSQLite} {
		t.Run(engine, func(t *testing.T) {
			db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir(), Engine: engine}, newTestLogger())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			ctx := context.Background()
			if err := db.SaveSoul(ctx, &core.Soul{ID: "shop", WorkspaceID: "default", Name: "Shop", Type: core.CheckHTTP}); err != nil {
				t.Fatal(err)
			}
			message := fmt.Sprintf("%02000d", 1)
			var checks []*core.Judgment
			for i := range 5000 {
				checks = append(checks, &core.Judgment{ID: fmt.Sprintf("j%d", i), SoulID: "shop", WorkspaceID: "default",
					Status: core.SoulAlive, Message: message, Timestamp: time.Now().Add(-time.Duration(i) * time.Minute)})
			}
			if err := db.SaveJudgments(ctx, checks); err != nil {
				t.Fatal(err)
			}
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			records, ok, err := NewManager(db, t.TempDir(), newTestLogger()).collectRecords(false)
			runtime.ReadMemStats(&after)
			if err != nil || !ok {
				t.Fatal(ok, err)
			}
			if _, ok := records["default/souls/shop"]; !ok {
				t.Errorf("control: the monitor is not in the backup: %d records", len(records))
			}
			for key := range records {
				if isTypedKey(key) || isHistoryKey(key) || isNodeLocalKey(key) {
					t.Errorf("%s does not belong in the records", key)
				}
			}
			if engine != core.StorageEngineFeather {
				return // rows pass through memory one at a time; the peak is what counts there
			}
			if used := after.TotalAlloc - before.TotalAlloc; used > 2<<20 {
				t.Errorf("EXPECTED: under 2 MB for a few settings ACTUAL: %d MB", used>>20)
			}
		})
	}
}
