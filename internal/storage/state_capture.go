package storage

import (
	"errors"
	"fmt"
	"strings"

	"github.com/AnubisWatch/anubiswatch/internal/raft"
)

const raftPrefix = "raft/"

// CaptureApplicationState fixes the present state of every key outside "raft/"
// for reading while the store goes on changing. The caller closes it.
func (db *CobaltDB) CaptureApplicationState() (raft.StateCapture, error) {
	db.closedMu.Lock()
	closed := db.closed
	db.closedMu.Unlock()
	if closed {
		return nil, fmt.Errorf("database is closed")
	}
	if db.kv != nil {
		kv, err := db.kv.capture()
		if err != nil {
			return nil, fmt.Errorf("capture state: %w", err)
		}
		return &stateCapture{db: db, kv: kv}, nil
	}
	c := &stateCapture{db: db}
	db.data.mu.RLock()
	defer db.data.mu.RUnlock()
	// A stored value is replaced as a whole, never changed in place, so keeping
	// the slices is enough and copies nothing.
	return c, db.eachStored(func(key string, value []byte) error {
		if !strings.HasPrefix(key, raftPrefix) {
			c.records = append(c.records, storedRecord{key, value})
		}
		return nil
	})
}

type storedRecord struct {
	key   string
	value []byte
}

type stateCapture struct {
	db      *CobaltDB
	kv      backendCapture // nil for the built-in engine
	records []storedRecord
}

func (c *stateCapture) Each(fn func(key string, value []byte) error) error {
	decoded := func(key string, stored []byte) error {
		value, err := c.db.decodeStoredValue(key, stored)
		if err != nil {
			return err
		}
		return fn(key, value)
	}
	if c.kv == nil {
		for _, r := range c.records {
			if err := decoded(r.key, r.value); err != nil {
				return err
			}
		}
		return nil
	}
	for _, part := range [][2]string{{"", raftPrefix}, {prefixEnd(raftPrefix), ""}} {
		var fnErr error
		err := c.kv.scan(part[0], part[1], false, func(key string, value []byte) bool {
			fnErr = decoded(key, value)
			return fnErr == nil
		})
		if err := errors.Join(fnErr, err); err != nil {
			return err
		}
	}
	return nil
}

func (c *stateCapture) Close() error {
	c.records = nil
	if c.kv == nil {
		return nil
	}
	return c.kv.close()
}
