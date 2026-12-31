package storage

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A full disk must refuse the write whole, keep what was stored, and be over
// once there is space again, without a restart.
func TestSQLiteSurvivesAFullDisk(t *testing.T) {
	dir := t.TempDir()
	db := openStore(t, dir, core.StorageEngineSQLite, "")
	if err := db.Put("kept", []byte("before")); err != nil {
		t.Fatal(err)
	}
	limit := func(pages int) {
		t.Helper()
		if _, err := db.kv.(*sqliteBackend).writer.ExecContext(background, fmt.Sprintf("PRAGMA max_page_count = %d", pages)); err != nil {
			t.Fatal(err)
		}
	}
	limit(1) // the present size: SQLite does not go below it
	batch := map[string][]byte{"kept": []byte("after"), "new": bytes.Repeat([]byte("x"), 500_000)}
	if err := db.putMany(batch); err == nil || !strings.Contains(err.Error(), "full") {
		t.Fatalf("a write without space: %v", err)
	}
	if got, err := db.Get("kept"); err != nil || string(got) != "before" {
		t.Fatalf("after the refused write: %q, %v", got, err)
	}
	if _, err := db.Get("new"); err == nil {
		t.Fatal("half of the refused write was stored")
	}

	limit(1 << 20)
	if err := db.putMany(batch); err != nil {
		t.Fatalf("with space again: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openStore(t, dir, core.StorageEngineSQLite, "")
	if got, err := db.Get("kept"); err != nil || string(got) != "after" {
		t.Fatalf("after a restart: %q, %v", got, err)
	}
}
