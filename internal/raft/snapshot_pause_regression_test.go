package raft_test

import (
	"encoding/json"
	"fmt"
	"io"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/raft"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// gatedSnapshots stops the writer of the first snapshot after index 1 (which a
// new cluster takes of the data it finds) at its first byte until the gate opens.
type gatedSnapshots struct {
	raft.SnapshotStore
	started chan struct{}
	gate    chan struct{}
	once    sync.Once
}

func (s *gatedSnapshots) Create(version, index, term uint64, configuration []byte) (raft.SnapshotSink, error) {
	sink, err := s.SnapshotStore.Create(version, index, term, configuration)
	if err != nil {
		return nil, err
	}
	gated := false
	if index > 1 {
		s.once.Do(func() { gated = true })
	}
	if !gated {
		return sink, nil
	}
	return &gatedSink{PendingSnapshotSink: sink.(raft.PendingSnapshotSink), s: s}, nil
}

type gatedSink struct {
	raft.PendingSnapshotSink
	s    *gatedSnapshots
	once sync.Once
}

func (k *gatedSink) Write(p []byte) (int, error) {
	k.once.Do(func() { close(k.s.started); <-k.s.gate })
	return k.PendingSnapshotSink.Write(p)
}

type pauseNode struct {
	node      *raft.Node
	db        *storage.CobaltDB
	snapshots *gatedSnapshots
	files     *storage.FileSnapshotStore
}

func startPauseNode(t *testing.T, engine string) *pauseNode {
	t.Helper()
	logger := restoreIdxLogger(t)
	db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir(), Engine: engine}, logger)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	files, err := storage.NewFileSnapshotStore(db)
	if err != nil {
		t.Fatal(err)
	}
	p := &pauseNode{db: db, files: files, snapshots: &gatedSnapshots{
		SnapshotStore: files, started: make(chan struct{}), gate: make(chan struct{}),
	}}
	cfg := core.RaftConfig{
		NodeID: "n1", BindAddr: "127.0.0.1:0", AdvertiseAddr: "127.0.0.1:0", Bootstrap: true,
		ElectionTimeout:   core.Duration{Duration: 150 * time.Millisecond},
		HeartbeatTimeout:  core.Duration{Duration: 50 * time.Millisecond},
		CommitTimeout:     core.Duration{Duration: 50 * time.Millisecond},
		MaxAppendEntries:  64,
		SnapshotThreshold: 8, TrailingLogs: 2,
	}
	p.node, err = raft.NewNodeWithStableStore(cfg, storage.NewCobaltDBLogStore(db), storage.NewCobaltDBStableStore(db),
		p.snapshots, raft.NewStorageFSM(db), logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.node.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.node.Stop() })
	for deadline := time.Now().Add(20 * time.Second); !p.node.IsLeader(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no leader")
		}
	}
	return p
}

func (p *pauseNode) set(key, value string) error {
	_, _, _, err := p.node.Apply(core.FSMCommand{Op: core.FSMSet, Key: key, Value: []byte(value)}, 5*time.Second)
	return err
}

// Writing a snapshot of 300 MB took 20 seconds, and nothing was applied
// meanwhile: every change made on that server waited for it or timed out.
func TestChangesAreAppliedWhileASnapshotIsWritten(t *testing.T) {
	for _, engine := range []string{core.StorageEngineFeather, core.StorageEngineSQLite} {
		t.Run(engine, func(t *testing.T) {
			p := startPauseNode(t, engine)
			var open sync.Once
			release := func() { open.Do(func() { close(p.snapshots.gate) }) }
			t.Cleanup(release)

			// The control: without a snapshot the same change goes through.
			if err := p.set("ws/kept", "before"); err != nil {
				t.Fatalf("control: %v", err)
			}
			if err := p.set("ws/removed", "before"); err != nil {
				t.Fatalf("control: %v", err)
			}
			started := false
			for i := 0; i < 50 && !started; i++ {
				_ = p.set(fmt.Sprintf("ws/fill-%d", i), "x")
				select {
				case <-p.snapshots.started:
					started = true
				case <-time.After(20 * time.Millisecond):
				}
			}
			if !started {
				t.Fatal("no snapshot was started")
			}

			if err := p.set("ws/kept", "after"); err != nil {
				t.Fatalf("a change while a snapshot is written: %v", err)
			}
			if err := p.set("ws/later", "after"); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := p.node.Apply(core.FSMCommand{Op: core.FSMDelete, Key: "ws/removed"}, 5*time.Second); err != nil {
				t.Fatal(err)
			}
			release()

			// The snapshot holds the state of its index, not the changes since.
			var image map[string][]byte
			for deadline := time.Now().Add(10 * time.Second); image == nil; time.Sleep(5 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the snapshot was not published")
				}
				metas, err := p.files.List()
				if err != nil || len(metas) == 0 || metas[0].Index <= 1 {
					continue
				}
				src, err := p.files.Open(metas[0].ID)
				if err != nil {
					continue
				}
				data, err := io.ReadAll(src)
				_ = src.Close()
				if err != nil {
					t.Fatal(err)
				}
				if err := json.Unmarshal(data, &image); err != nil {
					t.Fatal(err)
				}
			}
			if string(image["ws/kept"]) != "before" || string(image["ws/removed"]) != "before" || image["ws/later"] != nil {
				t.Fatalf("snapshot mixes moments: kept=%q removed=%q later=%q", image["ws/kept"], image["ws/removed"], image["ws/later"])
			}
			if got, err := p.db.Get("ws/kept"); err != nil || string(got) != "after" {
				t.Fatalf("live value %q, %v", got, err)
			}
		})
	}
}
