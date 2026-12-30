package storage

import "testing"

func TestSnapshotPublicationOrder(t *testing.T) {
	run := func(late, first uint64) uint64 {
		db := newTestDB(t)
		defer db.Close()
		store := NewCobaltDBSnapshotStore(db)
		sink, err := store.Create(1, late, 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = sink.Write([]byte("late")); err != nil {
			t.Fatal(err)
		}
		ready, release, done := make(chan struct{}), make(chan struct{}), make(chan error, 1)
		go func() {
			close(ready)
			<-release
			done <- sink.Close()
		}()
		<-ready
		writeStoredSnapshot(t, store, first, []byte("first"))
		close(release)
		err = <-done
		if err != nil && late >= first {
			t.Fatal(err)
		}
		metas, e := store.List()
		if e != nil || len(metas) != 1 {
			t.Fatal(e)
		}
		payload := string(readStoredSnapshot(t, store, metas[0].ID))
		if late < first && metas[0].Index == first && (payload != "first" || err == nil) {
			t.Fatal("stale close must report failure and preserve data")
		}
		return metas[0].Index
	}
	for _, tc := range []struct {
		late, first uint64
		want        uint64
	}{
		{2, 1, 2},
		{1, 2, 2},
		{3, 9, 9},
		{4, 4, 4},
	} {
		if got := run(tc.late, tc.first); got != tc.want {
			t.Errorf("Close case %+v returned %v", tc, got)
		}
	}
}
