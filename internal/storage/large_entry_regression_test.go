package storage

import (
	"bytes"
	"testing"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// The leader stores a proposal with StoreLog, a follower with StoreLogs. An
// entry that fits the one must fit the other: a follower that can never store
// a committed entry stops there, and with it every later change.
func TestFollowerStoresEveryEntryTheLeaderAccepts(t *testing.T) {
	for _, key := range []string{"", "0123456789abcdef0123456789abcdef"} {
		cfg := core.StorageConfig{Path: t.TempDir(), Encryption: core.EncryptionConfig{Enabled: key != "", Key: key}}
		db, err := NewEngine(cfg, newTestLogger())
		if err != nil {
			t.Fatal(err)
		}
		logs := NewCobaltDBLogStore(db)
		accepted := 0
		for size := 100 << 10; size <= 1000<<10; size += 20 << 10 {
			entry := core.RaftLogEntry{Index: 1, Term: 1, Type: core.LogCommand, Data: bytes.Repeat([]byte("x"), size)}
			if err := logs.StoreLog(&entry); err != nil {
				if !core.IsRecordTooLarge(err) {
					t.Fatalf("%d bytes: %v", size, err)
				}
				continue
			}
			accepted = size
			small := core.RaftLogEntry{Index: 2, Term: 1, Type: core.LogCommand, Data: []byte("small")}
			if err := logs.StoreLogs([]core.RaftLogEntry{entry, small}); err != nil {
				t.Fatalf("the leader stores an entry of %d bytes, a follower does not: %v", size, err)
			}
		}
		if accepted < 400<<10 || accepted > 900<<10 {
			t.Fatalf("largest entry accepted: %d bytes", accepted)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if db, err = NewEngine(cfg, newTestLogger()); err != nil {
			t.Fatal(err)
		}
		var got core.RaftLogEntry
		if err := NewCobaltDBLogStore(db).GetLog(1, &got); err != nil || len(got.Data) != accepted {
			t.Fatalf("after a restart the entry has %d bytes, want %d (%v)", len(got.Data), accepted, err)
		}
		db.Close()
	}
}
