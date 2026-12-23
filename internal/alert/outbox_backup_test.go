package alert

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/backup"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A logical backup without history still contains pending deliveries. Restoring
// alerts replays them, so an old backup may result in a repeated notification.
func TestOutboxBackupRestoreReplayAndAlertSelection(t *testing.T) {
	t.Setenv("ANUBIS_BACKUP_ENCRYPTION_KEY", "outbox-test-key-with-sufficient-length")
	received := make(chan map[string]any, 2)
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer r.Body.Close()
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		received <- payload
		w.WriteHeader(http.StatusNoContent)
	}))
	defer receiver.Close()
	ctx := context.Background()
	srcDir := t.TempDir()
	src, err := storage.NewEngine(core.StorageConfig{Path: srcDir}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	ch := &core.AlertChannel{ID: "c", Name: "webhook", Type: core.ChannelWebHook, WorkspaceID: "default", Enabled: true, Config: map[string]any{"url": receiver.URL}}
	if err := src.SaveAlertChannel(ch); err != nil {
		t.Fatal(err)
	}
	producer := NewManager(nil, newTestLogger())
	producer.SetDeliveryOutbox(src)
	producer.channels[ch.ID] = ch
	producer.enqueueAlert(&core.AlertRule{ID: "rule", Channels: []string{"c"}}, &core.AlertEvent{ID: "event", RuleID: "rule", SoulID: "soul", WorkspaceID: "default", Status: core.SoulDead, Timestamp: time.Now().UTC()})
	if producer.GetStats().OutboxPersistFailed != 0 {
		t.Fatal("outbox admission failed")
	}
	bm := backup.NewManager(src, srcDir, newTestLogger())
	if err := bm.Init(); err != nil {
		t.Fatal(err)
	}
	archive, path, err := bm.Create(ctx, backup.Options{Encrypt: true, IncludeJudgments: false})
	if err != nil {
		t.Fatal(err)
	}
	if archive.Data.Records["default/alerts/outbox/event/c"] == nil {
		t.Fatal("pending delivery absent from no-history backup")
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}

	for _, includeAlerts := range []bool{true, false} {
		t.Run(map[bool]string{true: "alerts included", false: "alerts excluded"}[includeAlerts], func(t *testing.T) {
			dir := t.TempDir()
			cfg := core.StorageConfig{Path: dir}
			db, err := storage.NewEngine(cfg, newTestLogger())
			if err != nil {
				t.Fatal(err)
			}
			rm := backup.NewManager(nil, dir, newTestLogger())
			opts := backup.DefaultRestoreOptions()
			opts.IncludeAlerts = includeAlerts
			if err := rm.Restore(ctx, db, path, opts); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = storage.NewEngine(cfg, newTestLogger())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			items, err := db.ListPendingAlertDeliveries("default")
			if err != nil {
				t.Fatal(err)
			}
			if !includeAlerts {
				if len(items) != 0 {
					t.Fatalf("alerts-excluded restore has pending records: %+v", items)
				}
				return
			}
			if len(items) != 1 {
				t.Fatalf("pending records after restore = %d", len(items))
			}
			restored, err := db.GetAlertChannel("c", "default")
			if err != nil {
				t.Fatal(err)
			}
			consumer := NewManager(nil, newTestLogger())
			consumer.SetDeliveryOutbox(db)
			consumer.channels["c"] = restored
			consumer.flushOutbox()
			items, err = db.ListPendingAlertDeliveries("default")
			if err != nil || len(items) != 0 {
				t.Fatalf("replay pending=%+v err=%v", items, err)
			}
			select {
			case payload := <-received:
				if payload["id"] != "event" || payload["soul_id"] != "soul" || payload["status"] != "dead" {
					t.Fatalf("wrong replay payload: %+v", payload)
				}
			default:
				t.Fatal("restored notification was not delivered to the webhook")
			}
		})
	}
}
