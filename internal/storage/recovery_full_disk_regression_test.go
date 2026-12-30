package storage

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// Recovery compacts wal.log into a second file. When that file cannot be
// written (full disk) the intact log is still good: the server must start.
func TestRecoveryStartsWhenTheLogCannotBeCompacted(t *testing.T) {
	for _, tc := range []struct {
		name       string
		torn, full bool
	}{{"room (control)", false, false}, {"full disk", false, true}, {"full disk and torn tail", true, true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			open := func() *CobaltDB {
				t.Helper()
				db, err := NewEngine(core.StorageConfig{Path: dir}, newTestLogger())
				if err != nil {
					t.Fatal(err)
				}
				return db
			}
			db := open()
			for _, k := range []string{"a", "b", "gone"} {
				if err := db.Put(k, []byte(k)); err != nil {
					t.Fatal(err)
				}
			}
			if err := db.Delete("gone"); err != nil {
				t.Fatal(err)
			}
			_ = db.Close()
			wal := filepath.Join(dir, "wal.log")
			if tc.torn {
				f, err := os.OpenFile(wal, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				_, _ = f.Write([]byte{0, 0, 1, 0, '{', '"'})
				_ = f.Close()
			}
			block := wal + ".compact"
			if tc.full {
				if err := os.MkdirAll(filepath.Join(block, "x"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			db = open()
			if err := db.Put("c", []byte("c")); err != nil {
				t.Errorf("write after recovery: %v", err)
			}
			_ = db.Close()
			_ = os.RemoveAll(block)
			db = open()
			defer db.Close()
			for _, k := range []string{"a", "b", "c"} {
				if v, err := db.Get(k); err != nil || string(v) != k {
					t.Errorf("%s = %q, %v", k, v, err)
				}
			}
			if _, err := db.Get("gone"); err == nil {
				t.Error("a deleted key came back")
			}
		})
	}
}
