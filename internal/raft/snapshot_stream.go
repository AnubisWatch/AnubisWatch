package raft

import (
	"bufio"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

// A snapshot holds the whole application state, so it must never be collected
// in memory: writing one of 130 MB took several copies of it, which killed
// nodes limited to 768 MB. The log was still over its threshold after the
// restart, so the node tried again and was killed again. Everything below
// moves an image one key, or one chunk, at a time.
//
// The format is the one encoding/json gives a map[string][]byte, so nodes of
// different versions exchange snapshots during a rolling update.

// PendingSnapshotSink is a sink whose content can be read back before Close
// publishes it. A follower collects an incoming snapshot in it and checks the
// image first; without it the image is collected in memory.
type PendingSnapshotSink interface {
	SnapshotSink
	// Pending ends writing and opens what was written.
	Pending() (SnapshotSource, error)
}

// streamingStateReplacer is implemented by stores that can replace every
// non-"raft/" key while reading the image. each calls fn for every key.
type streamingStateReplacer interface {
	ReplaceApplicationStateFrom(each func(fn func(key string, value []byte) error) error) error
}

// StateCapture reads a store's application state as it was at one moment,
// while the store goes on changing.
type StateCapture interface {
	// Each calls fn for every key outside "raft/", in key order.
	Each(fn func(key string, value []byte) error) error
	// Close gives up what keeps the old state readable.
	Close() error
}

// stateCapturer is implemented by stores that can capture their state. It must
// be quick: nothing is applied meanwhile.
type stateCapturer interface {
	CaptureApplicationState() (StateCapture, error)
}

// captureState captures the state between two applied entries. It returns nil
// for a store that cannot do that.
func (f *StorageFSM) captureState() (StateCapture, error) {
	s, ok := f.store.(stateCapturer)
	if !ok {
		return nil, nil
	}
	f.mu.RLock()
	defer f.mu.RUnlock()
	return s.CaptureApplicationState()
}

// WriteSnapshot writes the application state to w. Raft's own log, hard state
// and snapshot metadata live in the same embedded database but are not FSM
// state; including them would make restore overwrite the consensus records
// that authorize the restore itself.
func (f *StorageFSM) WriteSnapshot(w io.Writer) error {
	capture, err := f.captureState()
	if err != nil {
		return err
	}
	if capture != nil {
		defer capture.Close()
		return writeImage(w, capture.Each)
	}

	f.mu.RLock()
	defer f.mu.RUnlock()
	keys, err := f.store.List("")
	if err != nil {
		return err
	}
	sort.Strings(keys)
	return writeImage(w, func(fn func(key string, value []byte) error) error {
		for _, key := range keys {
			if strings.HasPrefix(key, "raft/") {
				continue
			}
			value, err := f.store.Get(key)
			if err != nil {
				return fmt.Errorf("snapshot read key %q: %w", key, err)
			}
			if err := fn(key, value); err != nil {
				return err
			}
		}
		return nil
	})
}

// writeImage writes the snapshot image of the keys that each passes on.
func writeImage(w io.Writer, each func(fn func(key string, value []byte) error) error) error {
	bw := bufio.NewWriterSize(w, 64<<10)
	separator := "{"
	err := each(func(key string, value []byte) error {
		name, err := json.Marshal(key)
		if err != nil {
			return err
		}
		// bufio keeps the first write error and returns it from every later
		// write.
		_, _ = bw.WriteString(separator)
		_, _ = bw.Write(name)
		_, _ = bw.WriteString(`:"`)
		enc := base64.NewEncoder(base64.StdEncoding, bw)
		if _, err := enc.Write(value); err != nil {
			return err
		}
		if err := enc.Close(); err != nil {
			return err
		}
		separator = ","
		return bw.WriteByte('"')
	})
	if err != nil {
		return err
	}
	if separator == "{" {
		_ = bw.WriteByte('{')
	}
	_ = bw.WriteByte('}')
	return bw.Flush()
}

// readImage calls fn for every key of the snapshot image in r. It fails on an
// image that is cut off or followed by anything else.
func readImage(r io.Reader, fn func(key string, value []byte) error) error {
	dec := json.NewDecoder(bufio.NewReaderSize(r, 64<<10))
	if t, err := dec.Token(); err != nil {
		return fmt.Errorf("read snapshot: %w", err)
	} else if t != json.Delim('{') {
		return errors.New("read snapshot: not a key/value image")
	}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return fmt.Errorf("read snapshot: %w", err)
		}
		key, ok := t.(string)
		if !ok {
			return errors.New("read snapshot: malformed key")
		}
		var value []byte
		if err := dec.Decode(&value); err != nil {
			return fmt.Errorf("read snapshot key %q: %w", key, err)
		}
		if err := fn(key, value); err != nil {
			return err
		}
	}
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("read snapshot: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.New("read snapshot: unexpected data after the image")
	}
	return nil
}

func validateImage(open func() (io.ReadCloser, error)) error {
	r, err := open()
	if err != nil {
		return err
	}
	defer r.Close()
	return readImage(r, func(string, []byte) error { return nil })
}

// restoreFrom replaces the application state with the image that open returns.
// The caller has validated the image: a damaged one must not be found out
// after half of the state is replaced.
func (f *StorageFSM) restoreFrom(open func() (io.ReadCloser, error)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	r, err := open()
	if err != nil {
		return err
	}
	defer r.Close()

	if s, ok := f.store.(streamingStateReplacer); ok {
		err = s.ReplaceApplicationStateFrom(func(fn func(string, []byte) error) error { return readImage(r, fn) })
	} else {
		err = f.replaceState(r)
	}
	if err != nil {
		return err
	}
	// The writes go past the store's in-memory secondary indexes, which still
	// describe the pre-restore keyspace. Refresh them, otherwise every restored
	// judgment is unreachable via GetJudgmentNoCtx and the workspace index
	// stays stale until the next process restart.
	if ir, ok := f.store.(indexRebuilder); ok {
		ir.RebuildIndexes()
	}
	return nil
}

// replaceState clears and rewrites the application state key by key. Raft
// metadata shares the database and must remain intact.
func (f *StorageFSM) replaceState(r io.Reader) error {
	keys, err := f.store.List("")
	if err != nil {
		return err
	}
	for _, key := range keys {
		if strings.HasPrefix(key, "raft/") {
			continue
		}
		if err := f.store.Delete(key); err != nil {
			return err
		}
	}
	return readImage(r, func(key string, value []byte) error {
		if strings.HasPrefix(key, "raft/") {
			return nil
		}
		return f.store.Set(key, value)
	})
}

func readAllFrom(open func() (io.ReadCloser, error)) ([]byte, error) {
	r, err := open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

// saveSnapshot writes the FSM's state to the snapshot store and publishes it.
// It returns the size of the image.
func (n *Node) saveSnapshot(index, term uint64) (int, error) {
	sink, err := n.snapshot.Create(1, index, term, nil)
	if err != nil {
		return 0, fmt.Errorf("create snapshot: %w", err)
	}
	size := &countingWriter{w: sink}
	if s, ok := n.fsm.(interface{ WriteSnapshot(io.Writer) error }); ok {
		err = s.WriteSnapshot(size)
	} else {
		command, serr := n.fsm.Snapshot()
		if err = serr; err == nil {
			_, err = size.Write(command.Value)
		}
	}
	if err != nil {
		_ = sink.Cancel()
		return 0, fmt.Errorf("write snapshot: %w", err)
	}
	if err := sink.Close(); err != nil {
		return 0, fmt.Errorf("publish snapshot: %w", err)
	}
	return size.n, nil
}

// writeCaptured writes a captured state to the snapshot store and publishes it.
// It runs beside the apply loop.
func (n *Node) writeCaptured(capture StateCapture, index, term uint64) {
	defer n.snapshotInProgress.Store(false)
	defer capture.Close()
	err := n.publishCaptured(capture, index, term)
	switch {
	case err == nil:
		n.compactLog(index)
	case errors.Is(err, errSnapshotSuperseded), n.shutdown.Load():
		n.logger.Debug("Snapshot abandoned", "index", index, "reason", err)
	default:
		n.logger.Error("Failed to take a snapshot", "error", err)
	}
}

var errSnapshotSuperseded = errors.New("a newer snapshot arrived from the leader")

func (n *Node) publishCaptured(capture StateCapture, index, term uint64) error {
	sink, err := n.snapshot.Create(1, index, term, nil)
	if err != nil {
		return fmt.Errorf("create snapshot: %w", err)
	}
	size := &countingWriter{w: sink}
	err = writeImage(size, func(fn func(key string, value []byte) error) error {
		return capture.Each(func(key string, value []byte) error {
			if n.shutdown.Load() {
				return errors.New("the node is stopping")
			}
			return fn(key, value)
		})
	})
	if p, ok := sink.(PendingSnapshotSink); ok && err == nil {
		// Bring the file to the disk now: Close below runs under applyMu.
		var written SnapshotSource
		if written, err = p.Pending(); err == nil {
			_ = written.Close()
		}
	}
	if err != nil {
		_ = sink.Cancel()
		return fmt.Errorf("write snapshot: %w", err)
	}

	// The leader may have replaced this node's state in the meantime. Its
	// snapshot is newer and the log now starts there: it must stay.
	n.applyMu.Lock()
	defer n.applyMu.Unlock()
	n.mu.RLock()
	superseded := index <= max(n.logBase, n.lastSnapshotIndex)
	n.mu.RUnlock()
	if superseded {
		_ = sink.Cancel()
		return errSnapshotSuperseded
	}
	if err := sink.Close(); err != nil {
		return fmt.Errorf("publish snapshot: %w", err)
	}
	n.mu.Lock()
	n.lastSnapshotIndex = index
	n.mu.Unlock()
	n.snapshotBytes = size.n
	return nil
}

type countingWriter struct {
	w io.Writer
	n int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += n
	return n, err
}

// snapshotInstall is a snapshot that is being received. Its chunks go to the
// snapshot store's own pending sink, or to memory for stores without one.
type snapshotInstall struct {
	index uint64
	term  uint64
	size  uint64
	sink  PendingSnapshotSink
	data  bytes.Buffer
}

func (n *Node) newSnapshotInstall(index, term uint64) (*snapshotInstall, error) {
	in := &snapshotInstall{index: index, term: term}
	if n.snapshot == nil {
		return in, nil
	}
	sink, err := n.snapshot.Create(1, index, term, nil)
	if err != nil {
		return nil, err
	}
	if p, ok := sink.(PendingSnapshotSink); ok {
		in.sink = p
		return in, nil
	}
	return in, sink.Cancel()
}

func (in *snapshotInstall) write(p []byte) error {
	in.size += uint64(len(p))
	if in.sink != nil {
		_, err := in.sink.Write(p)
		return err
	}
	_, err := in.data.Write(p)
	return err
}

// pending opens the received image before it is published.
func (in *snapshotInstall) pending() (io.ReadCloser, error) {
	if in.sink != nil {
		return in.sink.Pending()
	}
	return io.NopCloser(bytes.NewReader(in.data.Bytes())), nil
}

// publish makes the image the node's snapshot and returns how to open it.
func (in *snapshotInstall) publish(store SnapshotStore) (func() (io.ReadCloser, error), error) {
	if in.sink != nil {
		sink := in.sink
		in.sink = nil
		if err := sink.Close(); err != nil {
			return nil, err
		}
		id := sink.ID()
		return func() (io.ReadCloser, error) { return store.Open(id) }, nil
	}
	if store != nil {
		sink, err := store.Create(1, in.index, in.term, nil)
		if err != nil {
			return nil, err
		}
		if _, err := sink.Write(in.data.Bytes()); err != nil {
			_ = sink.Cancel()
			return nil, err
		}
		if err := sink.Close(); err != nil {
			return nil, err
		}
	}
	return in.pending, nil
}

// dropIncomingLocked ends the transfer in progress and removes what it
// collected, unless that was published. Caller holds n.snapshotMu.
func (n *Node) dropIncomingLocked() {
	if in := n.incomingSnapshot; in != nil && in.sink != nil {
		_ = in.sink.Cancel()
	}
	n.incomingSnapshot = nil
}
