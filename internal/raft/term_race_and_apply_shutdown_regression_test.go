package raft

import (
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestNodeTermAndCurrentTermConcurrentElectionRaceFree(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := core.RaftConfig{
		NodeID:           "node-term-race",
		BindAddr:         "127.0.0.1:0",
		ElectionTimeout:  core.Duration{Duration: 40 * time.Millisecond},
		HeartbeatTimeout: core.Duration{Duration: 15 * time.Millisecond},
		CommitTimeout:    core.Duration{Duration: 500 * time.Millisecond},
		Bootstrap:        true,
	}
	node, err := NewNode(cfg, NewInMemoryLogStore(), NewInMemorySnapshotStore(), NewStorageFSM(NewInMemoryStorage()), logger)
	if err != nil {
		t.Fatal(err)
	}

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
					_ = node.Term()
					_ = node.CurrentTerm()
				}
			}
		}()
	}

	if err := node.Start(); err != nil {
		close(stop)
		wg.Wait()
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !node.IsLeader() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	close(stop)
	wg.Wait()
	if err := node.Stop(); err != nil {
		t.Fatal(err)
	}
	if node.Term() == 0 || node.Term() != node.CurrentTerm() {
		t.Fatalf("unexpected term=%d currentTerm=%d", node.Term(), node.CurrentTerm())
	}
}

type shutdownGatedFSM struct {
	started chan struct{}
	release chan struct{}
}

func (f *shutdownGatedFSM) Apply(log *core.RaftLogEntry) interface{} {
	if log.Type == core.LogCommand {
		select {
		case f.started <- struct{}{}:
		default:
		}
		<-f.release
	}
	return nil
}
func (f *shutdownGatedFSM) Snapshot() (core.FSMCommand, error) { return core.FSMCommand{}, nil }
func (f *shutdownGatedFSM) Restore([]byte) error               { return nil }

func TestNodeApplyUnblocksOnStopWithErrShutdown(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := core.RaftConfig{
		NodeID:           "node-apply-stop",
		BindAddr:         "127.0.0.1:0",
		ElectionTimeout:  core.Duration{Duration: 40 * time.Millisecond},
		HeartbeatTimeout: core.Duration{Duration: 15 * time.Millisecond},
		CommitTimeout:    core.Duration{Duration: 500 * time.Millisecond},
		Bootstrap:        true,
	}
	fsm := &shutdownGatedFSM{started: make(chan struct{}, 1), release: make(chan struct{})}
	node, err := NewNode(cfg, NewInMemoryLogStore(), NewInMemorySnapshotStore(), fsm, logger)
	if err != nil {
		t.Fatal(err)
	}
	if err := node.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for !node.IsLeader() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !node.IsLeader() {
		close(fsm.release)
		_ = node.Stop()
		t.Fatal("node never became leader")
	}

	applyDone := make(chan error, 1)
	go func() {
		_, _, _, err := node.Apply(core.FSMCommand{Op: core.FSMSet, Key: "k", Value: []byte("v")}, 5*time.Second)
		applyDone <- err
	}()
	<-fsm.started

	stopDone := make(chan struct{})
	go func() {
		_ = node.Stop()
		close(stopDone)
	}()

	select {
	case err := <-applyDone:
		var re *core.RaftError
		if !errors.As(err, &re) || re.Code != core.ErrShutdown {
			close(fsm.release)
			<-stopDone
			t.Fatalf("Apply err = %v, want ErrShutdown", err)
		}
	case <-time.After(1 * time.Second):
		close(fsm.release)
		<-stopDone
		t.Fatal("Apply remained blocked after Stop()")
	}
	close(fsm.release)
	<-stopDone
}
