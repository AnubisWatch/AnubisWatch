package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

const testStorageKey = "0123456789abcdef0123456789abcdef"

func openStore(t *testing.T, dir, engine, key string) *CobaltDB {
	t.Helper()
	db, err := tryOpenStore(dir, engine, key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func tryOpenStore(dir, engine, key string) (*CobaltDB, error) {
	return NewEngine(core.StorageConfig{Path: dir, Engine: engine,
		Encryption: core.EncryptionConfig{Enabled: key != "", Key: key}}, newTestLogger())
}

func everything(t *testing.T, db *CobaltDB) map[string][]byte {
	t.Helper()
	all, err := db.PrefixScan("")
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func sameRecords(a, b map[string][]byte) bool { return maps.EqualFunc(a, b, bytes.Equal) }

// TestBackends is what every engine has to do, whichever database is behind
// it. A new one is added to the list.
func TestBackends(t *testing.T) {
	for _, engine := range []string{core.StorageEngineFeather, core.StorageEngineSQLite} {
		for _, key := range []string{"", testStorageKey} {
			t.Run(fmt.Sprintf("%s/encrypted=%t", engine, key != ""), func(t *testing.T) {
				testBackend(t, engine, key)
			})
		}
	}
}

func testBackend(t *testing.T, engine, key string) {
	dir := t.TempDir()
	db := openStore(t, dir, engine, key)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	want := map[string][]byte{
		"a":               []byte("1"),
		"ws/x/1":          []byte("one"),
		"ws/x/10":         []byte("ten"),
		"ws/x/2":          {},
		"ws/x/é":          []byte("\x00\xff binary"),
		"ws/x/\U0010ffff": []byte("last"),
		"ws/x0":           []byte("after the prefix"),
		"ws/X/1":          []byte("another case"),
		"ws/x/%_'\"":      []byte("special characters"),
	}
	must(db.PutAll(want))
	if got := everything(t, db); !sameRecords(got, want) {
		t.Fatalf("stored %q, want %q", got, want)
	}

	keys, err := db.List("ws/x/")
	must(err)
	if ordered := []string{"ws/x/%_'\"", "ws/x/1", "ws/x/10", "ws/x/2", "ws/x/é", "ws/x/\U0010ffff"}; !slices.Equal(keys, ordered) {
		t.Errorf("List = %q, want %q", keys, ordered)
	}
	in, err := db.RangeScan("ws/x/1", "ws/x/2")
	must(err)
	if got := slices.Sorted(maps.Keys(in)); !slices.Equal(got, []string{"ws/x/1", "ws/x/10"}) {
		t.Errorf("RangeScan leaves out its end and nothing else: %q", got)
	}
	some, err := db.SelectRecords(func(key string) bool { return key == "a" || key == "ws/x/2" })
	must(err)
	if !sameRecords(some, map[string][]byte{"a": want["a"], "ws/x/2": {}}) {
		t.Errorf("SelectRecords = %q", some)
	}
	if none, err := db.RangeScan("b", "a"); err != nil || len(none) != 0 {
		t.Errorf("reversed range = %q, %v", none, err)
	}
	if v, err := db.Get("ws/x/2"); err != nil || v == nil || len(v) != 0 {
		t.Errorf("an empty value is not a missing one: %v, %v", v, err)
	}
	var missing *core.NotFoundError
	if _, err := db.Get("ws/x"); !errors.As(err, &missing) {
		t.Errorf("missing key: %v", err)
	}

	// Values handed in and out are the caller's own.
	value := []byte("mine")
	must(db.Put("own", value))
	value[0] = 'X'
	got, err := db.Get("own")
	must(err)
	got[1] = 'X'
	if again, _ := db.Get("own"); string(again) != "mine" {
		t.Errorf("the stored value changed with the caller's: %q", again)
	}

	// A capture keeps the state it was taken of, without Raft's own records.
	must(db.Delete("own"))
	must(db.PutAll(map[string][]byte{"raft/log/1": []byte("entry"), "raft0": []byte("not raft's")}))
	capture, err := db.CaptureApplicationState()
	must(err)
	captured := map[string][]byte{"raft0": []byte("not raft's")}
	maps.Copy(captured, want)
	must(db.PutAll(map[string][]byte{"a": []byte("changed"), "new": []byte("later")}))
	must(db.Delete("ws/x/1"))
	var order []string
	seen := make(map[string][]byte)
	must(capture.Each(func(key string, value []byte) error {
		order, seen[key] = append(order, key), value
		return nil
	}))
	if !sameRecords(seen, captured) || !slices.IsSorted(order) {
		t.Errorf("captured %q in order %q, want %q", seen, order, captured)
	}
	stop := errors.New("stop")
	if err := capture.Each(func(string, []byte) error { return stop }); !errors.Is(err, stop) {
		t.Errorf("the reader's error is lost: %v", err)
	}
	must(capture.Close())
	must(db.deleteMany([]string{"raft/log/1", "raft0", "new"}))
	must(db.Put("ws/x/1", want["ws/x/1"]))

	must(db.Put("a", []byte("2")))
	must(db.Delete("own"))
	must(db.Delete("never there"))
	must(db.deleteMany([]string{"ws/x/1", "ws/x/10"}))
	want["a"] = []byte("2")
	delete(want, "ws/x/1")
	delete(want, "ws/x/10")

	if err := db.Put("big", make([]byte, maxWALEntryBytes)); !core.IsRecordTooLarge(err) {
		t.Errorf("a value over the limit: %v", err)
	}
	if key != "" {
		for _, name := range []string{walFile, sqliteFile, sqliteFile + "-wal"} {
			if data, _ := os.ReadFile(filepath.Join(dir, name)); bytes.Contains(data, []byte("another case")) {
				t.Errorf("%s holds a value in clear text", name)
			}
		}
	}

	// Writers and readers at once; a batch is never seen in part.
	var wg sync.WaitGroup
	for w := range 4 {
		wg.Go(func() {
			for i := range 25 {
				v := fmt.Appendf(nil, "%d-%d", w, i)
				if err := db.putMany(map[string][]byte{"pair/a": v, "pair/b": v}); err != nil {
					t.Error(err)
				}
				if both, err := db.PrefixScan("pair/"); err != nil || !bytes.Equal(both["pair/a"], both["pair/b"]) {
					t.Errorf("half a batch: %q, %v", both, err)
				}
			}
		})
	}
	wg.Wait()
	must(db.DeletePrefix("pair/"))
	must(db.Checkpoint())
	must(db.Ping())

	if _, err := tryOpenStore(dir, engine, key); !errors.Is(err, ErrDataDirLocked) {
		t.Errorf("a second opener: %v", err)
	}
	must(db.Close())
	if db.Ping() == nil || db.Put("late", nil) == nil {
		t.Error("a closed store answers")
	}
	if key != "" {
		if _, err := tryOpenStore(dir, engine, testStorageKey+"x"); err == nil {
			t.Error("opened with the wrong key")
		}
		if _, err := tryOpenStore(dir, engine, ""); err == nil {
			t.Error("opened without the key")
		}
	}
	if got := everything(t, openStore(t, dir, "", key)); !sameRecords(got, want) {
		t.Fatalf("after reopening %q, want %q", got, want)
	}
}

// Both engines hold the same records, and each conversion keeps all of them.
func TestChangingTheEngineKeepsEveryRecord(t *testing.T) {
	for _, key := range []string{"", testStorageKey} {
		t.Run(fmt.Sprintf("encrypted=%t", key != ""), func(t *testing.T) {
			dir := t.TempDir()
			ctx := context.Background()
			db := openStore(t, dir, core.StorageEngineFeather, key)
			if err := db.SaveSoul(ctx, &core.Soul{ID: "shop", WorkspaceID: "acme", Name: "Shop", Type: core.CheckHTTP}); err != nil {
				t.Fatal(err)
			}
			var checks []*core.Judgment
			for i := range 3000 {
				checks = append(checks, &core.Judgment{ID: fmt.Sprintf("j%d", i), SoulID: "shop", WorkspaceID: "acme",
					Status: core.SoulAlive, Timestamp: time.Now().Add(-time.Duration(i) * time.Minute)})
			}
			if err := db.SaveJudgments(ctx, checks); err != nil {
				t.Fatal(err)
			}
			if err := db.Delete("acme/judgment-idx/j2999"); err != nil {
				t.Fatal(err)
			}
			want := everything(t, db)

			for _, engine := range []string{core.StorageEngineSQLite, core.StorageEngineSQLite, core.StorageEngineFeather, core.StorageEngineSQLite} {
				if err := db.Close(); err != nil {
					t.Fatal(err)
				}
				db = openStore(t, dir, engine, key)
				if got := everything(t, db); !sameRecords(got, want) {
					t.Fatalf("%s: %d records, want %d", engine, len(got), len(want))
				}
				if soul, err := db.GetSoulNoCtx("shop"); err != nil || soul.Name != "Shop" {
					t.Errorf("%s: monitor by ID: %v", engine, err)
				}
				if j, err := db.GetJudgmentNoCtx("j7"); err != nil || j.ID != "j7" {
					t.Errorf("%s: check result by ID: %v", engine, err)
				}
				if ids := db.ListWorkspaceIDs(); !slices.Contains(ids, "acme") {
					t.Errorf("%s: workspaces %q", engine, ids)
				}
				// The next conversion must take what was written since.
				if err := db.Put("acme/x/"+engine, []byte("new")); err != nil {
					t.Fatal(err)
				}
				want["acme/x/"+engine] = []byte("new")
			}
		})
	}
}

// Whatever step a conversion to SQLite was cut off at, the next start has all
// the data.
func TestInterruptedConversionLosesNothing(t *testing.T) {
	put := func(t *testing.T, dir, engine, value string) {
		db := openStore(t, dir, engine, "")
		if err := db.Put("k", []byte(value)); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	check := func(t *testing.T, dir, engine string) {
		t.Helper()
		if v, err := openStore(t, dir, engine, "").Get("k"); err != nil || string(v) != "current" {
			t.Errorf("EXPECTED: current ACTUAL: %q, %v", v, err)
		}
	}
	for _, engine := range []string{"", core.StorageEngineFeather, core.StorageEngineSQLite} {
		t.Run("copy under way/"+engine, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, core.StorageEngineFeather, "current")
			if err := os.WriteFile(filepath.Join(dir, sqliteFile+".tmp"), []byte("half"), 0600); err != nil {
				t.Fatal(err)
			}
			check(t, dir, engine)
		})
		t.Run("copied, wal.log not yet moved/"+engine, func(t *testing.T) {
			dir, other := t.TempDir(), t.TempDir()
			put(t, other, core.StorageEngineSQLite, "old copy")
			put(t, dir, core.StorageEngineFeather, "current")
			if err := os.Rename(filepath.Join(other, sqliteFile), filepath.Join(dir, sqliteFile)); err != nil {
				t.Fatal(err)
			}
			check(t, dir, engine)
		})
		t.Run("wal.log moved, no guard yet/"+engine, func(t *testing.T) {
			dir := t.TempDir()
			put(t, dir, core.StorageEngineFeather, "current")
			put(t, dir, core.StorageEngineSQLite, "current")
			if err := removeOldEngineGuard(dir); err != nil {
				t.Fatal(err)
			}
			check(t, dir, engine)
		})
	}
}

// A version from before the choice of engine opens wal.log and nothing else.
// With the data elsewhere it has to fail rather than start empty.
func TestOlderVersionDoesNotStartEmpty(t *testing.T) {
	dir := t.TempDir()
	db := openStore(t, dir, core.StorageEngineSQLite, "")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if wal, err := newWAL(filepath.Join(dir, walFile)); err == nil {
		_ = wal.Close()
		t.Error("an older version would start with an empty store")
	}
}

func TestUnknownEngineIsRefused(t *testing.T) {
	if _, err := tryOpenStore(t.TempDir(), "mysql", ""); err == nil || !strings.Contains(err.Error(), "mysql") {
		t.Errorf("err = %v", err)
	}
}

// What was acknowledged is there after the process is killed.
func TestSQLiteSurvivesKill(t *testing.T) {
	if dir := os.Getenv("ANUBIS_TEST_KILL_DIR"); dir != "" {
		db, err := tryOpenStore(dir, core.StorageEngineSQLite, "")
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; ; i++ {
			v := fmt.Appendf(nil, "%d", i)
			if err := db.putMany(map[string][]byte{"a": v, "b": v}); err != nil {
				t.Fatal(err)
			}
			fmt.Printf("ack %d\n", i)
		}
	}
	dir := t.TempDir()
	for range 3 {
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestSQLiteSurvivesKill$")
		cmd.Env = append(os.Environ(), "ANUBIS_TEST_KILL_DIR="+dir)
		out, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		acked, buf := []byte{}, make([]byte, 4096)
		for !bytes.Contains(acked, []byte("ack 20\n")) {
			n, err := out.Read(buf)
			acked = append(acked, buf[:n]...)
			if err != nil {
				t.Fatalf("writer ended: %v\n%s", err, acked)
			}
		}
		_ = cmd.Process.Kill()
		for {
			n, err := out.Read(buf)
			acked = append(acked, buf[:n]...)
			if err != nil {
				break
			}
		}
		_ = cmd.Wait()
		last := -1
		for line := range strings.Lines(string(acked)) {
			if strings.HasSuffix(line, "\n") {
				_, _ = fmt.Sscanf(line, "ack %d", &last)
			}
		}
		db := openStore(t, dir, core.StorageEngineSQLite, "")
		a, _ := db.Get("a")
		b, _ := db.Get("b")
		stored := -1
		_, _ = fmt.Sscan(string(a), &stored)
		if stored < last || !bytes.Equal(a, b) {
			t.Errorf("acknowledged %d, stored a=%q b=%q", last, a, b)
		}
		_ = db.Close()
	}
}

// The guard says the data is in anubis.db. When that file is gone, a new empty
// one would hide the loss.
func TestMissingDatabaseIsNotReplacedByAnEmptyOne(t *testing.T) {
	for _, engine := range []string{"", core.StorageEngineFeather, core.StorageEngineSQLite} {
		t.Run(engine, func(t *testing.T) {
			dir := t.TempDir()
			if err := openStore(t, dir, core.StorageEngineSQLite, "").Close(); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(filepath.Join(dir, sqliteFile)); err != nil {
				t.Fatal(err)
			}
			if db, err := tryOpenStore(dir, engine, ""); err == nil {
				_ = db.Close()
				t.Error("started with an empty store")
			} else if !strings.Contains(err.Error(), sqliteFile) {
				t.Errorf("the error does not name the missing file: %v", err)
			}
		})
	}
}
