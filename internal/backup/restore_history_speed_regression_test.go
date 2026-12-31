package backup

import (
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// walFrames counts the entries of a store's log. Each one costs an fsync.
func walFrames(t *testing.T, dir string) int {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "wal.log"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for len(data) >= 4 {
		size := 4 + int(binary.BigEndian.Uint32(data))
		if size > len(data) {
			t.Fatalf("torn log after %d entries", n)
		}
		data = data[size:]
		n++
	}
	return n
}

// Every record of an archive was synced to disk by itself: a week's history of
// five monitors, a 3 MB file, took far longer than five minutes to restore.
func TestRestoreWritesHistoryInFewSyncs(t *testing.T) {
	const checks = 1000
	ctx := context.Background()
	open := func(dir string) *storage.CobaltDB {
		db, err := storage.NewEngine(core.StorageConfig{Path: dir, Engine: core.StorageEngineFeather}, newTestLogger())
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	start := time.Now().Add(-time.Hour).UTC()
	source := open(t.TempDir())
	defer source.Close()
	soul := &core.Soul{ID: "shop", WorkspaceID: "default", Name: "Shop", Type: core.CheckHTTP, Target: "https://example.com"}
	if err := source.SaveSoul(ctx, soul); err != nil {
		t.Fatal(err)
	}
	history := make([]*core.Judgment, checks)
	for i := range history {
		history[i] = &core.Judgment{ID: fmt.Sprintf("j%05d", i), SoulID: "shop", WorkspaceID: "default",
			Status: core.SoulAlive, Message: strings.Repeat("m", 100), Timestamp: start.Add(time.Duration(i) * time.Second)}
	}
	m := NewManager(source, t.TempDir(), newTestLogger())
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	records := map[string][]byte{}
	for i := range checks {
		records[fmt.Sprintf("default/ts/shop/1min/%d", start.Unix()+int64(i)*60)] = []byte(`{"count":1}`)
	}
	archive := &Backup{Version: backupVersionRecords, CreatedAt: time.Now().UTC(), BackupType: "full",
		Data: BackupData{Records: records, Judgments: history}}
	sum, err := m.calculateChecksum(archive)
	if err != nil {
		t.Fatal(err)
	}
	archive.Checksum = sum
	path := filepath.Join(t.TempDir(), "anubis_backup_history.json")
	if err := m.writeBackupFile(archive, path, Options{}); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	target := open(dir)
	if err := m.Restore(ctx, target, path, DefaultRestoreOptions()); err != nil {
		t.Fatal(err)
	}
	if err := target.Close(); err != nil {
		t.Fatal(err)
	}
	if n := walFrames(t, dir); n > checks/20 {
		t.Errorf("EXPECTED: at most %d syncs ACTUAL: %d for %d records", checks/20, n, 2*checks)
	}

	// Control: everything arrived and is found after a restart, by time and by ID.
	target = open(dir)
	defer target.Close()
	got, err := target.ListJudgments(ctx, "shop", start.Add(-time.Second), time.Now(), 0)
	if err != nil || len(got) != checks {
		t.Fatalf("restored %d of %d results: %v", len(got), checks, err)
	}
	for _, id := range []string{"j00000", "j00500", "j00999"} {
		if j, err := target.GetJudgmentNoCtx(id); err != nil || j.ID != id {
			t.Errorf("result %s is not found: %v", id, err)
		}
	}
	ts, err := target.PrefixScan("default/ts/shop/1min/")
	if err != nil || len(ts) != checks {
		t.Errorf("restored %d of %d summaries: %v", len(ts), checks, err)
	}
}

// A new server that has made a backup of its own holds another key. The
// refusal must say what to do: --allow-unsigned does not help there.
func TestRestoreNamesTheWayOutForAnotherServersKey(t *testing.T) {
	m := NewManager(&judgmentRegressionStorage{}, t.TempDir(), newTestLogger())
	if err := m.Init(); err != nil {
		t.Fatal(err)
	}
	_, path, err := m.Create(context.Background(), Options{})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Restore(context.Background(), &authOrderStore{}, path, DefaultRestoreOptions()); err != nil {
		t.Fatalf("control: its own archive was refused: %v", err)
	}

	other := NewManager(&judgmentRegressionStorage{}, t.TempDir(), newTestLogger())
	if err := other.Init(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := other.Create(context.Background(), Options{}); err != nil {
		t.Fatal(err)
	}
	opts := DefaultRestoreOptions()
	opts.AllowUnauthenticated = true
	err = other.Restore(context.Background(), &authOrderStore{}, path, opts)
	if err == nil {
		t.Fatal("an archive signed with another key was accepted")
	}
	for _, want := range []string{backupKeyEnv, other.keyFilePath(), "--allow-unsigned"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("EXPECTED: the error names %s ACTUAL: %v", want, err)
		}
	}
}
