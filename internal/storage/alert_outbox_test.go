package storage

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestPendingAlertDeliveriesSurviveRestartAndTrackChannels(t *testing.T) {
	for _, encrypted := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "encrypted"}[encrypted], func(t *testing.T) {
			cfg := core.StorageConfig{Path: t.TempDir(), Encryption: core.EncryptionConfig{Enabled: encrypted, Key: "local-test-key-0123456789"}}
			db, err := NewEngine(cfg, newTestLogger())
			if err != nil {
				t.Fatal(err)
			}
			deliver := core.PendingAlertDelivery{Event: core.AlertEvent{ID: "event", WorkspaceID: "workspace-a", SoulID: "s", Status: core.SoulDead}, ChannelID: "first"}
			first := deliver
			deliver.ChannelID = "second"
			deliver.Attempts = 2
			deliver.NextAttempt = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			if err := db.SavePendingAlertDeliveries([]*core.PendingAlertDelivery{&first, &deliver}); err != nil {
				t.Fatal(err)
			}
			deliver.Event.WorkspaceID = "workspace-b"
			if err := db.SavePendingAlertDelivery(&deliver); err != nil {
				t.Fatal(err)
			}
			if err := db.DeletePendingAlertDelivery("workspace-a", "event", "first"); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			db, err = NewEngine(cfg, newTestLogger())
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			a, err := db.ListPendingAlertDeliveries("workspace-a")
			if err != nil || len(a) != 1 || a[0].ChannelID != "second" || a[0].Attempts != 2 || !a[0].NextAttempt.Equal(deliver.NextAttempt) {
				t.Fatalf("workspace a after restart: %+v, %v", a, err)
			}
			b, err := db.ListPendingAlertDeliveries("workspace-b")
			if err != nil || len(b) != 1 || b[0].Event.WorkspaceID != "workspace-b" {
				t.Fatalf("workspace b after restart: %+v, %v", b, err)
			}
		})
	}
}

func TestPendingAlertDeliveryRecoversAfterAbruptExit(t *testing.T) {
	const envPath = "ANUBIS_TEST_OUTBOX_PATH"
	if path := os.Getenv(envPath); path != "" {
		db, err := NewEngine(core.StorageConfig{Path: path}, newTestLogger())
		if err != nil {
			os.Exit(2)
		}
		d := &core.PendingAlertDelivery{Event: core.AlertEvent{ID: "event", WorkspaceID: "default"}, ChannelID: "channel"}
		if err := db.SavePendingAlertDelivery(d); err != nil {
			os.Exit(3)
		}
		// Deliberately bypass Close and deferred cleanup, as with a killed process.
		os.Exit(0)
	}
	path := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestPendingAlertDeliveryRecoversAfterAbruptExit$")
	cmd.Env = append(os.Environ(), envPath+"="+path)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child: %v: %s", err, output)
	}
	db, err := NewEngine(core.StorageConfig{Path: path}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	items, err := db.ListPendingAlertDeliveries("default")
	if err != nil || len(items) != 1 || items[0].ChannelID != "channel" {
		t.Fatalf("pending after abrupt exit: %+v, %v", items, err)
	}
}

func TestPendingAlertDeliveryRejectsInvalidKeysAndCorruption(t *testing.T) {
	db, err := NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, d := range []*core.PendingAlertDelivery{
		nil,
		{Event: core.AlertEvent{WorkspaceID: "w", ID: ""}, ChannelID: "c"},
		{Event: core.AlertEvent{WorkspaceID: "w/other", ID: "e"}, ChannelID: "c"},
		{Event: core.AlertEvent{WorkspaceID: "w", ID: "e"}, ChannelID: "c/other"},
		{Event: core.AlertEvent{WorkspaceID: "w", ID: "e"}, ChannelID: "c", Attempts: -1},
	} {
		if err := db.SavePendingAlertDelivery(d); err == nil {
			t.Fatalf("accepted invalid delivery: %+v", d)
		}
	}
	valid := &core.PendingAlertDelivery{Event: core.AlertEvent{WorkspaceID: "w", ID: "event"}, ChannelID: "channel"}
	if err := db.SavePendingAlertDeliveries([]*core.PendingAlertDelivery{valid, nil}); err == nil {
		t.Fatal("accepted invalid batch")
	}
	if got, err := db.ListPendingAlertDeliveries("w"); err != nil || len(got) != 0 {
		t.Fatalf("invalid batch wrote a partial record: %+v, %v", got, err)
	}
	if err := db.SavePendingAlertDeliveries([]*core.PendingAlertDelivery{valid, valid}); err == nil {
		t.Fatal("accepted duplicate channel records in batch")
	}
	if _, err := db.ListPendingAlertDeliveries(""); err == nil {
		t.Fatal("accepted empty workspace")
	}
	if err := db.Put("w/alerts/outbox/event/channel", []byte("broken")); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ListPendingAlertDeliveries("w"); err == nil {
		t.Fatal("corrupt pending delivery was silently ignored")
	}
}

func TestIncidentAndPendingDeliveryCommitTogether(t *testing.T) {
	cfg := core.StorageConfig{Path: t.TempDir()}
	db, err := NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	incident := &core.Incident{ID: "i", WorkspaceID: "w", Status: core.IncidentOpen}
	if err := db.SaveIncident(incident); err != nil {
		t.Fatal(err)
	}
	resolved := *incident
	resolved.Status = core.IncidentResolved
	bad := &core.PendingAlertDelivery{Event: core.AlertEvent{ID: "e", WorkspaceID: "other"}, ChannelID: "c"}
	if err := db.SaveIncidentAndPendingAlertDeliveries(&resolved, []*core.PendingAlertDelivery{bad}); err == nil {
		t.Fatal("accepted mismatched workspace")
	}
	stored, err := db.GetIncident("i")
	if err != nil || stored.Status != core.IncidentOpen {
		t.Fatalf("failed batch changed incident: %+v, %v", stored, err)
	}
	good := *bad
	good.Event.WorkspaceID = "w"
	if err := db.SaveIncidentAndPendingAlertDeliveries(&resolved, []*core.PendingAlertDelivery{&good}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = NewEngine(cfg, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	stored, err = db.GetIncident("i")
	if err != nil || stored.Status != core.IncidentResolved {
		t.Fatalf("incident after restart: %+v, %v", stored, err)
	}
	items, err := db.ListPendingAlertDeliveries("w")
	if err != nil || len(items) != 1 || items[0].Event.ID != "e" {
		t.Fatalf("deliveries after restart: %+v, %v", items, err)
	}
}

func TestIncidentAndPendingDeliveryFsyncFailureDoesNotPublishEither(t *testing.T) {
	db, err := NewEngine(core.StorageConfig{Path: t.TempDir()}, newTestLogger())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	incident := &core.Incident{ID: "i", WorkspaceID: "w", Status: core.IncidentOpen}
	if err := db.SaveIncident(incident); err != nil {
		t.Fatal(err)
	}
	resolved := *incident
	resolved.Status = core.IncidentResolved
	delivery := &core.PendingAlertDelivery{Event: core.AlertEvent{ID: "e", WorkspaceID: "w"}, ChannelID: "c"}
	original := walSyncSeam
	walSyncSeam = func(*os.File) error { return syscall.EIO }
	err = db.SaveIncidentAndPendingAlertDeliveries(&resolved, []*core.PendingAlertDelivery{delivery})
	walSyncSeam = original
	if !errors.Is(err, syscall.EIO) {
		t.Fatalf("expected fsync error, got %v", err)
	}
	stored, err := db.GetIncident("i")
	if err != nil || stored.Status != core.IncidentOpen {
		t.Fatalf("incident after fsync failure: %+v, %v", stored, err)
	}
	items, err := db.ListPendingAlertDeliveries("w")
	if err != nil || len(items) != 0 {
		t.Fatalf("deliveries after fsync failure: %+v, %v", items, err)
	}
}
