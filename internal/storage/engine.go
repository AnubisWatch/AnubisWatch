package storage

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"iter"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// CobaltDB implements a B+Tree-based embedded storage engine
// optimized for time-series monitoring data with MVCC support.
type CobaltDB struct {
	path       string
	lock       *os.File // exclusive lock on <path>/LOCK, held until Close
	kv         backend  // the database in use; nil for the built-in engine below
	data       *btreeIndex
	wal        *writeAheadLog
	mu         sync.RWMutex
	logger     *slog.Logger
	closed     bool
	closedMu   sync.Mutex
	btreeOrder int        // Configurable B+Tree order
	encryptor  *encryptor // AES-256-GCM encryption (nil if disabled)

	// writeMu makes a Put/Delete's WAL append and B+Tree apply a single atomic
	// step (so the durable log order always matches the in-memory apply order)
	// and lets checkpointing snapshot a consistent live state with no write in
	// flight.
	writeMu sync.Mutex
	// checkpointMu serializes checkpoints, which write their snapshot
	// without writeMu.
	checkpointMu sync.Mutex
	// Shared by snapshot-store wrappers over this engine so readers cannot
	// race publication and cleanup of immutable snapshot chunks.
	snapshotMu sync.Mutex

	// Background checkpoint (WAL compaction) lifecycle. checkpointBaseline is
	// the WAL size just after the last checkpoint; the next checkpoint fires
	// once the WAL grows past max(minWALCheckpointBytes, 2*baseline).
	stopCh           chan struct{}
	stopOnce         sync.Once
	bgWG             sync.WaitGroup
	checkpointBaseMu sync.Mutex
	checkpointBaseSz int64

	// Secondary indexes for O(1) lookups by ID (replaces O(n) PrefixScan)
	soulIndex        map[string]string // soulID -> workspaceID
	judgmentIndex    map[string]string // judgmentID -> workspaceID
	channelIndex     map[string]string // channelID -> workspaceID
	ruleIndex        map[string]string // ruleID -> workspaceID
	journeyIndex     map[string]string // journeyID -> workspaceID
	incidentIndex    map[string]string // incidentID -> workspaceID
	statusPageIndex  map[string]string // statusPageID -> workspaceID
	dashboardIndex   map[string]string // dashboardID -> workspaceID
	maintenanceIndex map[string]string // maintenanceWindowID -> workspaceID
	alertEventIndex  map[string]string // alertEventID -> workspaceID

	// workspaceIndex tracks all known workspace IDs so cross-workspace
	// queries (ListStatusPages, ListDashboards, retention, GetStorageStats)
	// can iterate workspaces instead of scanning every key in the B+Tree.
	// Order of first appearance is preserved for deterministic listing.
	workspaceIndex map[string]struct{}
	workspaceOrder []string

	// walCorruptSkipped counts damaged WAL regions that recovery skipped
	// (only possible with ANUBIS_WAL_SKIP_CORRUPT=1 or at the torn tail).
	walCorruptSkipped int
}

// btreeIndex is an in-memory B+Tree index (simplified for Phase 1)
type btreeIndex struct {
	root       *btreeNode
	nextSeq    uint64
	mu         sync.RWMutex
	btreeOrder int // B+Tree order
}

// scanAllNodes returns all key-value pairs in the B+Tree
func (idx *btreeIndex) scanAllNodes() (map[string][]byte, error) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()

	result := make(map[string][]byte)

	// Find leftmost leaf node
	node := idx.root
	for !node.isLeaf {
		if len(node.children) == 0 {
			return result, nil
		}
		node = node.children[0]
	}

	// Scan through all leaf nodes
	for node != nil {
		for i, key := range node.keys {
			if node.values[i] != nil {
				result[key] = node.values[i]
			}
		}
		node = node.next
	}

	return result, nil
}

type btreeNode struct {
	isLeaf   bool
	keys     []string
	values   [][]byte
	children []*btreeNode
	next     *btreeNode // For leaf node chaining
}

const (
	// Default order of B+Tree (balanced for most workloads)
	defaultBTreeOrder = 32

	// Minimum B+Tree order
	minBTreeOrder = 4

	// Maximum B+Tree order
	maxBTreeOrder = 256

	// WAL writes and recovery must agree on the maximum encoded entry size.
	maxWALEntryBytes = 1024 * 1024

	// minWALCheckpointBytes is the floor below which the WAL is never
	// compacted — avoids churning on tiny datasets.
	minWALCheckpointBytes = 8 * 1024 * 1024 // 8 MiB

	// walCheckpointInterval is how often the background loop evaluates whether
	// the WAL has grown enough to warrant a checkpoint.
	walCheckpointInterval = 30 * time.Second
)

// validateResourceID checks that a resource ID does not contain '/', which
// would break the key format "workspaceID/type/resourceID".  All IDs generated
// by core.GenerateID() (Crockford Base32 ULIDs) are safe; this guard catches
// user-supplied or imported IDs that could corrupt the key hierarchy.
func validateResourceID(id, entity string) error {
	if strings.Contains(id, "/") {
		return fmt.Errorf("invalid %s ID %q: must not contain '/'", entity, id)
	}
	return nil
}

// writeAheadLog provides crash recovery
type writeAheadLog struct {
	path string
	file *os.File
	mu   sync.Mutex
	// size tracks bytes written to the current WAL generation. It resets on
	// recovery/rewrite and drives checkpoint (compaction) decisions so the WAL
	// cannot grow without bound at runtime. It is also the offset of the end
	// of the last complete entry, used to cut off a partially written one.
	size int64
	// broken is set when a failed write or fsync could not be rolled back;
	// every later write is refused so nothing is acknowledged after garbage.
	broken error
	// gen counts rewrites and truncations; a checkpoint that wrote its
	// snapshot without the lock installs it only if gen is unchanged.
	gen uint64
}

// NewEngine creates a new CobaltDB storage engine
func NewEngine(config core.StorageConfig, logger *slog.Logger) (*CobaltDB, error) {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(os.Stdout, nil))
	}

	// Ensure data directory exists (0700 = owner read/write/execute only)
	if err := os.MkdirAll(config.Path, 0700); err != nil {
		return nil, fmt.Errorf("failed to create data directory: %w", err)
	}

	// Refuse to share the directory: recovery rewrites wal.log, which would
	// orphan the WAL file another live engine is still appending to.
	lock, err := acquireDirLock(config.Path)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			_ = lock.Close()
		}
	}()

	want, live, err := chooseEngine(config)
	if err != nil {
		return nil, err
	}
	var db *CobaltDB
	if want == core.StorageEngineSQLite {
		if live == core.StorageEngineFeather {
			logger.Info("Converting the storage to SQLite; this can take a minute")
			if err := convertToSQLite(config, logger); err != nil {
				return nil, fmt.Errorf("convert storage to SQLite (the current data is unchanged): %w", err)
			}
			// The old engine held everything in memory; do not keep that.
			debug.FreeOSMemory()
		}
		db, err = openOnBackend(config, logger)
	} else {
		if live == core.StorageEngineSQLite {
			logger.Info("Converting the storage to the built-in engine; this can take a minute")
			if err := convertToFeather(config, logger); err != nil {
				return nil, fmt.Errorf("convert storage to the built-in engine: %w", err)
			}
		}
		db, err = openFeather(config, logger)
	}
	if err != nil {
		return nil, err
	}
	db.lock = lock

	// Rebuild secondary indexes from existing data
	if err := db.rebuildSecondaryIndexes(); err != nil {
		if db.kv != nil {
			_ = db.kv.close()
			return nil, fmt.Errorf("read the stored records: %w", err)
		}
		logger.Warn("Secondary index rebuild failed", "err", err)
	}

	// Start the background loop that keeps the files from growing past what
	// the data needs.
	db.bgWG.Add(1)
	go db.checkpointLoop()

	ok = true
	logger.Info("Storage opened", "path", config.Path, "engine", want)
	return db, nil
}

// storageEncryptor returns the encryptor for config, or nil when encryption is
// off.
//
// When Encryption.Enabled is true the caller MUST supply a non-empty key.
// An error here (empty key, HKDF init failure, etc.) prevents the engine
// from starting so the operator cannot accidentally run with unencrypted
// storage while believing encryption is active.
func storageEncryptor(config core.StorageConfig, logger *slog.Logger) (*encryptor, error) {
	if !config.Encryption.Enabled {
		return nil, nil
	}
	if config.Encryption.Key == "" {
		return nil, fmt.Errorf("encryption is enabled but encryption.key is empty")
	}
	enc, err := newEncryptor(config.Encryption.Key)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize encryption: %w", err)
	}
	if len(config.Encryption.Key) < core.RecommendedEncryptionKeyBytes {
		logger.Warn("Storage encryption key is shorter than recommended",
			"bytes", len(config.Encryption.Key), "recommended", core.RecommendedEncryptionKeyBytes)
	}
	logger.Info("Encryption enabled (AES-256-GCM)")
	return enc, nil
}

// newStore returns a store without any database behind it.
func newStore(path string, enc *encryptor, logger *slog.Logger) *CobaltDB {
	return &CobaltDB{
		path:      path,
		logger:    logger.With("component", "storage"),
		encryptor: enc,
		// Initialize secondary indexes for O(1) lookups
		soulIndex:        make(map[string]string),
		judgmentIndex:    make(map[string]string),
		channelIndex:     make(map[string]string),
		ruleIndex:        make(map[string]string),
		journeyIndex:     make(map[string]string),
		incidentIndex:    make(map[string]string),
		statusPageIndex:  make(map[string]string),
		dashboardIndex:   make(map[string]string),
		maintenanceIndex: make(map[string]string),
		alertEventIndex:  make(map[string]string),
		workspaceIndex:   make(map[string]struct{}),
		workspaceOrder:   nil,
		stopCh:           make(chan struct{}),
	}
}

// openOnBackend opens a store on SQLite. The caller holds the directory lock.
func openOnBackend(config core.StorageConfig, logger *slog.Logger) (*CobaltDB, error) {
	enc, err := storageEncryptor(config, logger)
	if err != nil {
		return nil, err
	}
	kv, err := openSQLite(filepath.Join(config.Path, sqliteFile))
	if err != nil {
		return nil, err
	}
	db := newStore(config.Path, enc, logger)
	db.kv = kv
	if err = db.verifyEncryptionKey(); err == nil {
		err = writeOldEngineGuard(config.Path)
	}
	if err != nil {
		_ = kv.close()
		return nil, err
	}
	return db, nil
}

// openFeather opens the built-in engine: wal.log replayed into memory. The
// caller holds the directory lock.
func openFeather(config core.StorageConfig, logger *slog.Logger) (*CobaltDB, error) {
	// Validate and apply B+Tree order configuration
	btreeOrder := defaultBTreeOrder
	if config.BTreeOrder > 0 {
		btreeOrder = config.BTreeOrder
		if btreeOrder < minBTreeOrder {
			btreeOrder = minBTreeOrder
			logger.Warn("B+Tree order too low, using minimum", "configured", config.BTreeOrder, "minimum", minBTreeOrder)
		} else if btreeOrder > maxBTreeOrder {
			btreeOrder = maxBTreeOrder
			logger.Warn("B+Tree order too high, using maximum", "configured", config.BTreeOrder, "maximum", maxBTreeOrder)
		}
	}

	// Initialize WAL
	walPath := filepath.Join(config.Path, "wal.log")
	wal, err := newWALSeam(walPath)
	if err != nil {
		return nil, fmt.Errorf("failed to initialize WAL: %w", err)
	}
	enc, err := storageEncryptor(config, logger)
	if err != nil {
		_ = wal.Close()
		return nil, err
	}

	// Initialize B+Tree index with configured order
	index := &btreeIndex{
		root: &btreeNode{
			isLeaf: true,
			keys:   make([]string, 0),
			values: make([][]byte, 0),
		},
		btreeOrder: btreeOrder,
	}

	db := newStore(config.Path, enc, logger)
	db.data = index
	db.wal = wal
	db.btreeOrder = btreeOrder

	// Recovery errors other than an explicitly tolerated torn tail are fatal.
	// Continuing with an empty in-memory tree would make durable data appear
	// deleted and allow new writes to overwrite the only recovery evidence.
	if err := recoverFromWALSeam(db); err != nil {
		_ = wal.Close()
		return nil, fmt.Errorf("failed to recover WAL: %w", err)
	}

	// Refuse to run with a key that does not match the data (or with no key
	// for an encrypted store): every read would fail and new writes would be
	// sealed under a second key, leaving a mixed database.
	if err := db.verifyEncryptionKey(); err != nil {
		_ = wal.Close()
		return nil, err
	}

	// Remove any stale compaction temp file left by a crash mid-checkpoint;
	// recovery only ever reads wal.log, so a leftover .compact is safe to drop.
	_ = os.Remove(walPath + ".compact")

	// Baseline the checkpoint size to the WAL's post-recovery size.
	db.checkpointBaseSz = db.wal.currentSize()

	return db, nil
}

// closeFiles closes the built-in engine's log.
func (db *CobaltDB) closeFiles() {
	if db.wal != nil {
		db.wal.Close()
	}
}

// eachStored calls fn for every live record of the built-in engine in key
// order, with its value as stored: encrypted when encryption is on.
func (db *CobaltDB) eachStored(fn func(key string, value []byte) error) error {
	node := db.data.root
	for !node.isLeaf {
		node = node.children[0]
	}
	for ; node != nil; node = node.next {
		for i, key := range node.keys {
			if node.values[i] != nil {
				if err := fn(key, node.values[i]); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// Close shuts down the storage engine
func (db *CobaltDB) Close() error {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return nil
	}
	db.closed = true
	db.closedMu.Unlock()

	// Stop the background checkpoint loop and wait for any in-flight checkpoint
	// to finish before closing the WAL file it operates on.
	if db.stopCh != nil {
		db.stopOnce.Do(func() { close(db.stopCh) })
		db.bgWG.Wait()
	}

	db.mu.Lock()
	defer db.mu.Unlock()

	var err error
	if db.kv != nil {
		err = db.kv.close()
	}
	// Sync WAL
	db.closeFiles()
	if db.lock != nil {
		_ = db.lock.Close()
	}

	db.logger.Info("Storage closed")
	return err
}

// Ping reports whether the store is usable. It is consumed by the REST
// readiness probe (/ready) so that a closed/wedged store is reflected as
// not-ready rather than always reporting healthy. It verifies the engine is
// open and that the B+Tree root is reachable under the data lock.
func (db *CobaltDB) Ping() error {
	db.closedMu.Lock()
	closed := db.closed
	db.closedMu.Unlock()
	if closed {
		return fmt.Errorf("database is closed")
	}

	if db.kv != nil {
		return db.kv.health()
	}

	// A WAL that refused writes after a failed fsync stays unusable until the
	// process restarts; readiness must say so instead of staying green while
	// every write fails.
	if err := db.wal.health(); err != nil {
		return err
	}

	db.data.mu.RLock()
	defer db.data.mu.RUnlock()
	if db.data.root == nil {
		return fmt.Errorf("storage engine not initialized")
	}
	return nil
}

// Get retrieves a value by key
func (db *CobaltDB) Get(key string) ([]byte, error) {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return nil, fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	if db.kv != nil {
		value, found, err := db.kv.get(key)
		if err != nil {
			return nil, fmt.Errorf("read %q: %w", key, err)
		}
		if !found {
			return nil, &core.NotFoundError{Entity: "key", ID: key}
		}
		return db.decodeStoredValue(key, value)
	}

	db.data.mu.RLock()
	defer db.data.mu.RUnlock()

	node := db.data.root
	for !node.isLeaf {
		idx := findChildIndex(node.keys, key)
		if idx >= len(node.children) {
			return nil, &core.NotFoundError{Entity: "key", ID: key}
		}
		node = node.children[idx]
	}

	idx := findKeyIndex(node.keys, key)
	if idx >= len(node.keys) || node.keys[idx] != key {
		return nil, &core.NotFoundError{Entity: "key", ID: key}
	}

	value := node.values[idx]
	// A nil value is a tombstone written by Delete; treat it as absent so
	// callers get a clean NotFound rather than a nil slice they attempt to
	// unmarshal (which surfaces as spurious "unexpected end of JSON input").
	if value == nil {
		return nil, &core.NotFoundError{Entity: "key", ID: key}
	}

	return db.decodeStoredValue(key, value)
}

// decodeStoredValue converts a physical B+Tree value into the logical value
// exposed by CobaltDB's read APIs. Point reads and scans must share this
// boundary; otherwise encryption-enabled scans leak ciphertext to callers that
// expect JSON or Raft records and silently drop data when decoding fails.
func (db *CobaltDB) decodeStoredValue(key string, value []byte) ([]byte, error) {
	if db.encryptor == nil {
		return bytes.Clone(value), nil
	}

	decrypted, err := db.encryptor.decrypt(value)
	if err != nil {
		return nil, fmt.Errorf("decrypt stored value for key %q: %w", key, err)
	}
	return nonNil(decrypted), nil
}

// Put stores a key-value pair
func (db *CobaltDB) Put(key string, value []byte) error {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	// Encrypt value if encryption is enabled
	var storeValue []byte
	if db.encryptor != nil {
		encrypted, err := db.encryptor.encrypt(value)
		if err != nil {
			return fmt.Errorf("encryption failed: %w", err)
		}
		storeValue = encrypted
	} else {
		storeValue = bytes.Clone(value)
	}

	if db.kv != nil {
		return db.writeBackend(map[string][]byte{key: storeValue})
	}

	// writeMu makes the WAL append and the tree apply a single atomic step so
	// the durable order matches the in-memory order, and so a concurrent
	// checkpoint sees a consistent live state.
	db.writeMu.Lock()
	defer db.writeMu.Unlock()

	// Write to WAL first
	if err := db.wal.Append(key, storeValue); err != nil {
		return fmt.Errorf("WAL append failed: %w", err)
	}

	db.data.mu.Lock()
	defer db.data.mu.Unlock()

	// Insert into B+Tree
	if err := db.data.insert(key, storeValue); err != nil {
		return err
	}

	db.data.nextSeq++
	return nil
}

// putMany publishes a compound write only after its complete checksummed WAL
// frame has been synced. The tree lock keeps readers from observing a subset.
func (db *CobaltDB) putMany(values map[string][]byte) error {
	db.closedMu.Lock()
	closed := db.closed
	db.closedMu.Unlock()
	if closed {
		return fmt.Errorf("database is closed")
	}
	if len(values) == 0 {
		return nil
	}
	stored := make(map[string][]byte, len(values))
	keys := make([]string, 0, len(values))
	for key, value := range values {
		var err error
		if db.encryptor != nil {
			stored[key], err = db.encryptor.encrypt(value)
			if err != nil {
				return fmt.Errorf("encryption failed: %w", err)
			}
		} else {
			stored[key] = bytes.Clone(value)
		}
		keys = append(keys, key)
	}
	if db.kv != nil {
		return db.writeBackend(stored)
	}
	sort.Strings(keys)
	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	// A batch encodes its values twice. A single one is written like Put does,
	// so that whatever Put accepts fits here too: a cluster follower stores with
	// this what the leader stored with Put.
	var err error
	if len(keys) == 1 {
		err = db.wal.Append(keys[0], stored[keys[0]])
	} else {
		err = db.wal.AppendBatch(stored)
	}
	if err != nil {
		return fmt.Errorf("WAL batch append failed: %w", err)
	}
	db.data.mu.Lock()
	defer db.data.mu.Unlock()
	for _, key := range keys {
		if err := db.data.insert(key, stored[key]); err != nil {
			return err
		}
	}
	db.data.nextSeq++
	return nil
}

// walBatchBudget bounds the estimated raw size of one batched WAL frame.
// A BATCH frame base64-encodes its values inside a JSON map, and that map is
// base64-encoded again inside the WAL entry, so the encoded frame is roughly
// 1.8x the raw bytes plus per-item overhead; this keeps it well under
// maxWALEntryBytes.
const walBatchBudget = 256 * 1024

// walBatchCost estimates one key/value's share of walBatchBudget, including
// JSON quoting and the encryption salt, nonce and tag.
func walBatchCost(key string, value []byte) int {
	return len(key) + len(value) + 96
}

// PutAll stores values like Put would one after another, in as few WAL frames
// (and fsyncs) as fit. After an error some of them may be stored.
func (db *CobaltDB) PutAll(values map[string][]byte) error {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	batch := make(map[string][]byte)
	size := 0
	for _, key := range keys {
		cost := walBatchCost(key, values[key])
		if size > 0 && size+cost > walBatchBudget {
			if err := db.putMany(batch); err != nil {
				return err
			}
			batch, size = make(map[string][]byte), 0
		}
		batch[key] = values[key]
		size += cost
	}
	return db.putMany(batch)
}

// deleteMany removes keys in one WAL frame and one fsync. A batch frame with
// nil values replays as tombstones, exactly like DELETE entries (older
// versions replay it the same way).
func (db *CobaltDB) deleteMany(keys []string) error {
	db.closedMu.Lock()
	closed := db.closed
	db.closedMu.Unlock()
	if closed {
		return fmt.Errorf("database is closed")
	}
	if len(keys) == 0 {
		return nil
	}
	tombstones := make(map[string][]byte, len(keys))
	for _, key := range keys {
		tombstones[key] = nil
	}
	if db.kv != nil {
		return db.writeBackend(tombstones)
	}
	sorted := append([]string(nil), keys...)
	sort.Strings(sorted)
	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	if err := db.wal.AppendBatch(tombstones); err != nil {
		return fmt.Errorf("WAL batch delete failed: %w", err)
	}
	db.data.mu.Lock()
	defer db.data.mu.Unlock()
	for _, key := range sorted {
		if err := db.data.insert(key, nil); err != nil {
			return err
		}
	}
	db.data.nextSeq++
	return nil
}

// Delete removes a key-value pair
func (db *CobaltDB) Delete(key string) error {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	if db.kv != nil {
		return db.writeBackend(map[string][]byte{key: nil})
	}

	db.writeMu.Lock()
	defer db.writeMu.Unlock()

	// Write delete marker to WAL
	if err := db.wal.AppendDelete(key); err != nil {
		return fmt.Errorf("WAL append failed: %w", err)
	}

	db.data.mu.Lock()
	defer db.data.mu.Unlock()

	// Mark as deleted (empty value means deleted in this simplified version)
	return db.data.insert(key, nil)
}

// writeBackend stores values, already encrypted, in the backend. It refuses a
// value the built-in engine cannot hold: in a cluster, a node still running
// that engine could not store what this one accepted.
func (db *CobaltDB) writeBackend(values map[string][]byte) error {
	const frame = 128 // JSON field names, timestamp and checksum
	for key, value := range values {
		if len(key)+(len(value)+2)/3*4+frame > maxWALEntryBytes {
			return fmt.Errorf("store %q: %w", key, &core.RecordTooLargeError{Limit: maxWALEntryBytes})
		}
	}
	if err := db.kv.write(values); err != nil {
		return fmt.Errorf("storage write failed: %w", err)
	}
	return nil
}

// scanBackend is the backend's side of PrefixScan and RangeScan.
func (db *CobaltDB) scanBackend(start, end string) (map[string][]byte, error) {
	result := make(map[string][]byte)
	var decodeErr error
	err := db.kv.scan(start, end, false, func(key string, value []byte) bool {
		if db.encryptor != nil {
			if value, decodeErr = db.decodeStoredValue(key, value); decodeErr != nil {
				return false
			}
		}
		result[key] = value
		return true
	})
	if err = errors.Join(err, decodeErr); err != nil {
		return nil, fmt.Errorf("scan [%q, %q): %w", start, end, err)
	}
	return result, nil
}

// Set stores a key-value pair (alias for Put to satisfy raft.Storage interface)
func (db *CobaltDB) Set(key string, value []byte) error {
	return db.Put(key, value)
}

// Checkpoint compacts the WAL: it rewrites the log to contain only the current
// live key/values, discarding superseded writes and delete tombstones. This
// bounds the on-disk WAL (the sole durable store for the in-memory B+Tree) to
// the live dataset instead of letting it grow unbounded at runtime. Reads run
// concurrently. Writes are blocked only while the snapshot is captured and
// while the new log is installed: the snapshot is written and fsynced without
// writeMu, and the writes made meanwhile are carried over from the old log's
// tail.
func (db *CobaltDB) Checkpoint() error {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	if db.kv != nil {
		return db.kv.maintain()
	}

	db.checkpointMu.Lock()
	defer db.checkpointMu.Unlock()

	db.writeMu.Lock()
	// Snapshot live entries with no write in flight. Tree values are stored
	// exactly as Append writes them (encrypted when encryption is on), so they
	// can be re-logged verbatim.
	db.data.mu.RLock()
	entries := make([]walEntry, 0)
	now := time.Now().UnixNano()
	node := db.data.root
	for node != nil && !node.isLeaf {
		if len(node.children) == 0 {
			node = nil
			break
		}
		node = node.children[0]
	}
	for node != nil {
		for i, key := range node.keys {
			if node.values[i] != nil {
				entries = append(entries, walEntry{Op: "PUT", Key: key, Value: node.values[i], Time: now})
			}
		}
		node = node.next
	}
	db.data.mu.RUnlock()
	db.wal.mu.Lock()
	offset, gen, broken := db.wal.size, db.wal.gen, db.wal.broken
	db.wal.mu.Unlock()
	db.writeMu.Unlock()
	if broken != nil {
		return fmt.Errorf("WAL is unusable, checkpoint skipped: %w", broken)
	}

	// The expensive part — serializing and fsyncing the whole live dataset —
	// runs while writes continue.
	checkpointSnapshotSeam()
	tmpPath, total, err := db.wal.writeCompact(entries)
	if err != nil {
		return err
	}

	db.writeMu.Lock()
	defer db.writeMu.Unlock()
	db.wal.mu.Lock()
	if db.wal.gen != gen || db.wal.broken != nil {
		db.wal.mu.Unlock()
		os.Remove(tmpPath)
		return fmt.Errorf("WAL changed during the checkpoint; it will be retried")
	}
	err = db.wal.installCompactLocked(tmpPath, total, offset)
	db.wal.mu.Unlock()
	if err != nil {
		return err
	}

	// After a successful checkpoint the WAL no longer contains tombstone
	// (nil-valued) entries, but the in-memory B+Tree still holds them.
	// Compact the tree to reclaim those slots and re-index in-memory maps
	// so judgmentIndex and friends don't accumulate stale entries until
	// the next process restart.
	// Hold both db.mu and db.data.mu: compactTree mutates the B+Tree and
	// rebuildIndexes writes index/workspace maps.
	db.mu.Lock()
	db.data.mu.Lock()
	db.compactTree()
	db.rebuildIndexes()
	db.data.mu.Unlock()
	db.mu.Unlock()

	db.checkpointBaseMu.Lock()
	db.checkpointBaseSz = db.wal.currentSize()
	db.checkpointBaseMu.Unlock()
	return nil
}

// compactTree removes nil-valued tombstone entries from the in-memory B+Tree
// by rebuilding it from scratch. Caller must hold db.data.mu.
// IMPORTANT: does NOT replace db.data — it rebuilds the tree under the existing
// root by collecting live entries, clearing the tree, and re-inserting.
func (db *CobaltDB) compactTree() {
	// Collect all live entries
	type kv struct {
		key   string
		value []byte
	}
	var live []kv
	node := db.data.root
	for node != nil && !node.isLeaf {
		if len(node.children) == 0 {
			node = nil
			break
		}
		node = node.children[0]
	}
	for node != nil {
		for i, key := range node.keys {
			if node.values[i] != nil {
				live = append(live, kv{key: key, value: node.values[i]})
			}
		}
		node = node.next
	}

	// Rebuild the tree in-place: create a fresh root and re-insert.
	// We mutate the existing btreeIndex fields directly rather than
	// replacing db.data, so callers don't lose their mutex reference.
	newRoot := &btreeNode{
		isLeaf: true,
		keys:   make([]string, 0),
		values: make([][]byte, 0),
	}
	// Reset the existing index in-place.
	db.data.root = newRoot
	db.data.nextSeq = 0
	for _, e := range live {
		_ = db.data.insert(e.key, e.value)
	}
	db.data.nextSeq = uint64(len(live))
}

// RebuildIndexes repopulates every in-memory secondary index from the durable
// keyspace, taking both locks it needs. Callers that replace the keyspace
// wholesale instead of going through the Save* helpers -- notably the Raft FSM
// snapshot install path in internal/raft -- must invoke this, or index-backed
// lookups such as GetJudgmentNoCtx will report NotFound for records that are
// present on disk.
func (db *CobaltDB) RebuildIndexes() {
	if db.kv != nil {
		if err := db.rebuildBackendIndexes(); err != nil {
			db.logger.Error("Secondary index rebuild failed", "err", err)
		}
		return
	}
	db.mu.Lock()
	defer db.mu.Unlock()
	db.data.mu.Lock()
	defer db.data.mu.Unlock()
	db.rebuildIndexes()
}

// rebuildIndexes clears and repopulates all in-memory secondary indexes by
// scanning the live B+Tree. Caller must hold db.mu (or db.data.mu when called
// from compactTree/Checkpoint which already holds it).
func (db *CobaltDB) rebuildIndexes() {
	// Reset all index maps
	db.soulIndex = make(map[string]string)
	db.judgmentIndex = make(map[string]string)
	db.channelIndex = make(map[string]string)
	db.ruleIndex = make(map[string]string)
	db.journeyIndex = make(map[string]string)
	db.incidentIndex = make(map[string]string)
	db.statusPageIndex = make(map[string]string)
	db.dashboardIndex = make(map[string]string)
	db.maintenanceIndex = make(map[string]string)
	db.alertEventIndex = make(map[string]string)
	db.workspaceIndex = make(map[string]struct{})
	db.workspaceOrder = make([]string, 0)

	// Scan the tree for all keys and rebuild indexes using the same
	// key-parsing logic as replayWAL.
	node := db.data.root
	for node != nil && !node.isLeaf {
		if len(node.children) == 0 {
			return
		}
		node = node.children[0]
	}
	for node != nil {
		for i, key := range node.keys {
			if node.values[i] == nil {
				continue
			}
			parts := strings.SplitN(key, "/", 3)
			if len(parts) < 2 {
				continue
			}
			workspaceID := parts[0]
			db.recordWorkspaceLocked(workspaceID)

			if len(parts) < 3 {
				continue
			}
			resourceType := parts[1]
			resourceID := parts[2]

			switch resourceType {
			case "souls":
				db.soulIndex[resourceID] = workspaceID
			case "judgment-idx":
				db.judgmentIndex[resourceID] = key
			case "channels":
				db.channelIndex[resourceID] = workspaceID
			case "rules":
				db.ruleIndex[resourceID] = workspaceID
			case "journeys":
				db.journeyIndex[resourceID] = workspaceID
			case "alerts":
				subParts := strings.SplitN(resourceID, "/", 2)
				subType := subParts[0]
				subID := ""
				if len(subParts) == 2 {
					subID = subParts[1]
				}
				switch subType {
				case "channels":
					db.channelIndex[subID] = workspaceID
				case "rules":
					db.ruleIndex[subID] = workspaceID
				case "incidents":
					db.incidentIndex[subID] = workspaceID
				case "events":
					if subID != "" {
						eventParts := strings.SplitN(subID, "/", 3)
						if len(eventParts) == 3 {
							db.alertEventIndex[eventParts[2]] = workspaceID
						}
					}
				}
			case "statuspages":
				if !strings.HasPrefix(resourceID, "subscriptions/") {
					db.statusPageIndex[resourceID] = workspaceID
				}
			case "dashboards":
				db.dashboardIndex[resourceID] = workspaceID
			case "maintenance":
				db.maintenanceIndex[resourceID] = workspaceID
			}
		}
		node = node.next
	}
}

// checkpointLoop periodically compacts the WAL once it has grown well past its
// live-data footprint. It exits when stopCh is closed (on Close).
func (db *CobaltDB) checkpointLoop() {
	defer db.bgWG.Done()
	ticker := time.NewTicker(walCheckpointInterval)
	defer ticker.Stop()
	for {
		select {
		case <-db.stopCh:
			return
		case <-ticker.C:
			db.maybeCheckpoint()
		}
	}
}

// maybeCheckpoint runs a checkpoint when the WAL has grown beyond
// max(minWALCheckpointBytes, 2*baseline), keeping amortized compaction cost
// bounded while capping WAL size at roughly twice the live dataset.
func (db *CobaltDB) maybeCheckpoint() {
	if db.kv != nil {
		if err := db.kv.maintain(); err != nil {
			db.logger.Warn("Storage maintenance failed", "err", err)
		}
		return
	}
	size := db.wal.currentSize()

	db.checkpointBaseMu.Lock()
	base := db.checkpointBaseSz
	db.checkpointBaseMu.Unlock()

	if size <= minWALCheckpointBytes {
		return
	}
	// The baseline is what the WAL held after the last checkpoint or at start.
	// Much of that can be deleted since: a Raft log of 700 MB was, and its
	// space would have come back only once the WAL had grown to 1.4 GB.
	base = min(base, db.liveWALBytes())
	if size <= max(int64(minWALCheckpointBytes), 2*base) {
		return
	}

	if err := db.Checkpoint(); err != nil {
		db.logger.Warn("WAL checkpoint failed", "err", err)
		return
	}
	db.logger.Info("WAL checkpoint complete",
		"wal_bytes_before", size, "wal_bytes_after", db.wal.currentSize())
}

// liveWALBytes estimates the size of a WAL holding only the live entries.
func (db *CobaltDB) liveWALBytes() int64 {
	const frame = 64 // length prefix, JSON field names and timestamp
	db.data.mu.RLock()
	defer db.data.mu.RUnlock()
	node := db.data.root
	for node != nil && !node.isLeaf {
		if len(node.children) == 0 {
			return 0
		}
		node = node.children[0]
	}
	var total int64
	for ; node != nil; node = node.next {
		for i, key := range node.keys {
			if value := node.values[i]; value != nil {
				total += int64(frame + len(key) + (len(value)+2)/3*4) // base64
			}
		}
	}
	return total
}

// DeletePrefix removes all key-value pairs with the given prefix
func (db *CobaltDB) DeletePrefix(prefix string) error {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	// Get all keys with prefix
	keys, err := db.List(prefix)
	if err != nil {
		return err
	}

	// Delete each key
	for _, key := range keys {
		if err := db.Delete(key); err != nil {
			return err
		}
	}

	return nil
}

// List returns all keys with the given prefix
func (db *CobaltDB) List(prefix string) ([]string, error) {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return nil, fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	var keys []string
	if db.kv != nil {
		err := db.kv.scan(prefix, prefixEnd(prefix), true, func(key string, _ []byte) bool {
			keys = append(keys, key)
			return true
		})
		if err != nil {
			return nil, fmt.Errorf("list %q: %w", prefix, err)
		}
		return keys, nil
	}

	db.data.mu.RLock()
	defer db.data.mu.RUnlock()

	if db.data.root == nil {
		return keys, nil
	}

	// Traverse down to find the leaf node where the prefix could exist
	node := db.data.root
	for !node.isLeaf {
		idx := findChildIndex(node.keys, prefix)
		if idx >= len(node.children) {
			if len(node.children) > 0 {
				node = node.children[len(node.children)-1]
			} else {
				return keys, nil
			}
		} else {
			node = node.children[idx]
		}
	}

	// Scan through leaf nodes starting from this node
	startIdx := findKeyIndex(node.keys, prefix)
	isFirstNode := true
	for node != nil {
		keysToScan := node.keys
		valuesToScan := node.values
		if isFirstNode {
			keysToScan = node.keys[startIdx:]
			valuesToScan = node.values[startIdx:]
			isFirstNode = false
		}
		for i, key := range keysToScan {
			if strings.HasPrefix(key, prefix) {
				if valuesToScan[i] != nil {
					keys = append(keys, key)
				}
			} else if key > prefix {
				// Since keys are sorted, once we see a key > prefix that doesn't start with prefix,
				// there can be no more matches.
				return keys, nil
			}
		}
		node = node.next
	}
	return keys, nil
}

func (db *CobaltDB) PrefixScan(prefix string) (map[string][]byte, error) {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return nil, fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	if db.kv != nil {
		return db.scanBackend(prefix, prefixEnd(prefix))
	}

	db.data.mu.RLock()
	defer db.data.mu.RUnlock()

	result := make(map[string][]byte)

	if db.data.root == nil {
		return result, nil
	}

	// Traverse down to find the leaf node where the prefix could exist
	node := db.data.root
	for !node.isLeaf {
		idx := findChildIndex(node.keys, prefix)
		if idx >= len(node.children) {
			if len(node.children) > 0 {
				node = node.children[len(node.children)-1]
			} else {
				return result, nil
			}
		} else {
			node = node.children[idx]
		}
	}

	// Scan through leaf nodes starting from this node
	startIdx := findKeyIndex(node.keys, prefix)
	isFirstNode := true
	for node != nil {
		keysToScan := node.keys
		valuesToScan := node.values
		if isFirstNode {
			keysToScan = node.keys[startIdx:]
			valuesToScan = node.values[startIdx:]
			isFirstNode = false
		}
		for i, key := range keysToScan {
			if strings.HasPrefix(key, prefix) {
				if valuesToScan[i] != nil {
					value, err := db.decodeStoredValue(key, valuesToScan[i])
					if err != nil {
						return nil, fmt.Errorf("prefix scan %q: %w", prefix, err)
					}
					result[key] = value
				}
			} else if key > prefix {
				// Since keys are sorted, once we see a key > prefix that doesn't start with prefix,
				// there can be no more matches.
				return result, nil
			}
		}
		node = node.next
	}

	return result, nil
}

// SelectRecords returns the records whose key want accepts, as of one moment.
// The others are stepped over without being copied or decrypted.
func (db *CobaltDB) SelectRecords(want func(key string) bool) (map[string][]byte, error) {
	db.closedMu.Lock()
	closed := db.closed
	db.closedMu.Unlock()
	if closed {
		return nil, fmt.Errorf("database is closed")
	}

	result := make(map[string][]byte)
	add := func(key string, value []byte) error {
		if !want(key) {
			return nil
		}
		value, err := db.decodeStoredValue(key, value)
		if err == nil {
			result[key] = value
		}
		return err
	}
	var err error
	if db.kv != nil {
		err = db.selectBackend(want, add)
	} else {
		db.data.mu.RLock()
		err = db.eachStored(add)
		db.data.mu.RUnlock()
	}
	if err != nil {
		return nil, err
	}
	return result, nil
}

// selectBackend passes the wanted records to add. It goes through the keys
// first and then reads only the stretches that are wanted: the check history
// between them can be a hundred times larger.
func (db *CobaltDB) selectBackend(want func(key string) bool, add func(key string, value []byte) error) error {
	capture, err := db.kv.capture() // both passes see the same moment
	if err != nil {
		return err
	}
	defer func() { _ = capture.close() }()
	var stretches [][2]string // first and last key
	inside := false
	err = capture.scan("", "", true, func(key string, _ []byte) bool {
		switch wanted := want(key); {
		case wanted && inside:
			stretches[len(stretches)-1][1] = key
		case wanted:
			stretches = append(stretches, [2]string{key, key})
			inside = true
		default:
			inside = false
		}
		return true
	})
	if err != nil {
		return err
	}
	for _, s := range stretches {
		var addErr error
		err := capture.scan(s[0], s[1]+"\x00", false, func(key string, value []byte) bool {
			addErr = add(key, value)
			return addErr == nil
		})
		if err := errors.Join(err, addErr); err != nil {
			return err
		}
	}
	return nil
}

// RangeScan returns all key-value pairs in the given range [start, end)
func (db *CobaltDB) RangeScan(start, end string) (map[string][]byte, error) {
	db.closedMu.Lock()
	if db.closed {
		db.closedMu.Unlock()
		return nil, fmt.Errorf("database is closed")
	}
	db.closedMu.Unlock()

	if db.kv != nil {
		if start >= end {
			return map[string][]byte{}, nil
		}
		return db.scanBackend(start, end)
	}

	db.data.mu.RLock()
	defer db.data.mu.RUnlock()

	result := make(map[string][]byte)

	if db.data.root == nil {
		return result, nil
	}

	// Traverse down to find the leaf node where start could exist
	node := db.data.root
	for !node.isLeaf {
		idx := findChildIndex(node.keys, start)
		if idx >= len(node.children) {
			if len(node.children) > 0 {
				node = node.children[len(node.children)-1]
			} else {
				return result, nil
			}
		} else {
			node = node.children[idx]
		}
	}

	// Scan through leaf nodes starting from this node
	for node != nil {
		for i, key := range node.keys {
			if key >= start {
				if key >= end {
					return result, nil
				}
				if node.values[i] != nil {
					value, err := db.decodeStoredValue(key, node.values[i])
					if err != nil {
						return nil, fmt.Errorf("range scan [%q, %q): %w", start, end, err)
					}
					result[key] = value
				}
			}
		}
		node = node.next
	}

	return result, nil
}

// B+Tree operations

func (idx *btreeIndex) insert(key string, value []byte) error {
	// If root is full, split it
	if len(idx.root.keys) >= idx.btreeOrder-1 {
		newRoot := &btreeNode{
			isLeaf:   false,
			children: []*btreeNode{idx.root},
		}
		newRoot.splitChild(0, idx.btreeOrder)
		idx.root = newRoot
	}

	idx.root.insertNonFull(key, value, idx.btreeOrder)
	return nil
}

func (n *btreeNode) splitChild(idx int, order int) {
	child := n.children[idx]

	// Create new node
	newNode := &btreeNode{
		isLeaf: child.isLeaf,
		keys:   make([]string, 0, order-1),
		values: make([][]byte, 0, order-1),
	}

	mid := (order - 1) / 2

	if child.isLeaf {
		// Leaf split: the separator key is COPIED up to the parent and every
		// key remains present in a leaf. The right leaf takes keys[mid+1:] and
		// the left leaf retains keys[:mid+1]. The separator is the smallest key
		// of the right leaf (keys[mid+1]), which matches findChildIndex's
		// routing (key >= separator descends right). Previously the middle key
		// was removed from the leaf entirely, silently losing one key on every
		// leaf split.
		separator := child.keys[mid+1]
		newNode.keys = append(newNode.keys, child.keys[mid+1:]...)
		newNode.values = append(newNode.values, child.values[mid+1:]...)
		child.keys = child.keys[:mid+1]
		child.values = child.values[:mid+1]
		newNode.next = child.next
		child.next = newNode

		n.keys = insertString(n.keys, idx, separator)
		n.children = insertNode(n.children, idx+1, newNode)
		return
	}

	// Internal split: the middle key is MOVED up (it separates the two child
	// subtrees and does not remain in either), and the children are
	// partitioned around it.
	newNode.children = make([]*btreeNode, 0, order)
	separator := child.keys[mid]
	newNode.keys = append(newNode.keys, child.keys[mid+1:]...)
	newNode.children = append(newNode.children, child.children[mid+1:]...)
	child.keys = child.keys[:mid]
	child.children = child.children[:mid+1]

	n.keys = insertString(n.keys, idx, separator)
	n.children = insertNode(n.children, idx+1, newNode)
}

func (n *btreeNode) insertNonFull(key string, value []byte, order int) {
	if n.isLeaf {
		// Insert into leaf
		idx := findKeyIndex(n.keys, key)
		if idx < len(n.keys) && n.keys[idx] == key {
			// Update existing key
			n.values[idx] = value
		} else {
			n.keys = insertString(n.keys, idx, key)
			n.values = insertBytes(n.values, idx, value)
		}
	} else {
		// Find child to descend
		idx := findChildIndex(n.keys, key)

		// Split child if full
		if len(n.children[idx].keys) >= order-1 {
			n.splitChild(idx, order)
			// After the split, n.keys[idx] is the separator (smallest key of
			// the right sibling). Route right when key >= separator, matching
			// findChildIndex so an update to a key equal to the separator lands
			// in the right leaf rather than creating a duplicate on the left.
			if key >= n.keys[idx] {
				idx++
			}
		}

		n.children[idx].insertNonFull(key, value, order)
	}
}

// Helper functions

func findKeyIndex(keys []string, key string) int {
	return sort.Search(len(keys), func(i int) bool {
		return keys[i] >= key
	})
}

func findChildIndex(keys []string, key string) int {
	return sort.Search(len(keys), func(i int) bool {
		return key < keys[i]
	})
}

func insertString(slice []string, idx int, val string) []string {
	result := make([]string, len(slice)+1)
	copy(result[:idx], slice[:idx])
	result[idx] = val
	copy(result[idx+1:], slice[idx:])
	return result
}

func insertBytes(slice [][]byte, idx int, val []byte) [][]byte {
	result := make([][]byte, len(slice)+1)
	copy(result[:idx], slice[:idx])
	result[idx] = val
	copy(result[idx+1:], slice[idx:])
	return result
}

func insertNode(slice []*btreeNode, idx int, val *btreeNode) []*btreeNode {
	result := make([]*btreeNode, len(slice)+1)
	copy(result[:idx], slice[:idx])
	result[idx] = val
	copy(result[idx+1:], slice[idx:])
	return result
}

// WAL operations

// newWALSeam is overwritten by tests to inject WAL creation failures.
var newWALSeam = newWAL

// recoverFromWALSeam is overwritten by tests to verify startup fails closed
// when recovery cannot complete.
var recoverFromWALSeam = func(db *CobaltDB) error { return db.recoverFromWAL() }

func newWAL(path string) (*writeAheadLog, error) {
	// G302: WAL contains committed judgments and may carry
	// sensitive verdicts; 0600 keeps multi-user hosts from
	// peeking at the on-disk log via /proc/<pid>/fd races.
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}

	return &writeAheadLog{
		path: path,
		file: f,
	}, nil
}

// walChecksum computes a CRC-32/IEEE checksum over the JSON representation of
// entry with the Crc32 field zeroed. This gives a deterministic checksum that
// covers all meaningful fields (op, key, value, time) and is backward-compatible:
// a Crc32 value of zero means "no checksum" (legacy entry).
func walChecksum(entry walEntry) (uint32, error) {
	entry.Crc32 = 0
	data, err := json.Marshal(entry)
	if err != nil {
		return 0, err
	}
	return crc32.ChecksumIEEE(data), nil
}

// writeEntryLocked marshals and appends one length-prefixed entry to the given
// file. The caller must hold w.mu. It returns the number of bytes written so
// callers can maintain the size counter. A CRC-32/IEEE checksum is computed
// over the entry's meaningful fields and embedded in the stored JSON.
func writeEntryLocked(f *os.File, entry walEntry) (int, error) {
	// Compute CRC32 checksum over the entry (covers op, key, value, time)
	csum, err := walChecksum(entry)
	if err != nil {
		return 0, fmt.Errorf("checksum computation failed: %w", err)
	}
	entry.Crc32 = csum

	data, _ := json.Marshal(entry)
	if len(data) > maxWALEntryBytes {
		return 0, &core.RecordTooLargeError{Limit: maxWALEntryBytes}
	}

	buf := make([]byte, 4+len(data))
	buf[0] = byte(len(data) >> 24 & 0xff)
	buf[1] = byte(len(data) >> 16 & 0xff)
	buf[2] = byte(len(data) >> 8 & 0xff)
	buf[3] = byte(len(data) & 0xff)
	copy(buf[4:], data)
	return walWriteSeam(f, buf)
}

// walWriteSeam and walSyncSeam are overwritten by tests to inject short
// writes and fsync failures.
var (
	// checkpointSnapshotSeam runs after a checkpoint released writeMu and
	// before it writes the snapshot.
	checkpointSnapshotSeam = func() {}
	walWriteSeam           = func(f *os.File, b []byte) (int, error) { return f.Write(b) }
	walSyncSeam            = func(f *os.File) error { return f.Sync() }
)

// appendLocked writes one entry and fsyncs it. The caller must hold w.mu.
//
// A failed write can leave part of the entry on disk (for example when the
// disk fills up). Recovery reads that partial entry as the end of the log, so
// any later entry appended after it would be silently dropped on the next
// restart. To keep later writes durable the partial bytes are cut off again;
// if that is not possible the WAL refuses all further writes.
func (w *writeAheadLog) appendLocked(entry walEntry) error {
	if w.broken != nil {
		return fmt.Errorf("WAL is unusable after an earlier write failure, restart required: %w", w.broken)
	}
	n, err := writeEntryLocked(w.file, entry)
	if err == nil {
		err = walSyncSeam(w.file)
		if err != nil {
			// After a failed fsync the kernel may have dropped the dirty
			// pages; nothing written since the last good sync can be trusted.
			w.broken = err
			_ = w.file.Truncate(w.size)
			return err
		}
		w.size += int64(n)
		return nil
	}
	if terr := w.file.Truncate(w.size); terr != nil {
		w.broken = fmt.Errorf("%w (truncating partial entry: %v)", err, terr)
	}
	return err
}

func (w *writeAheadLog) Append(key string, value []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appendLocked(walEntry{
		Op:    "PUT",
		Key:   key,
		Value: value,
		Time:  time.Now().UnixNano(),
	})
}

func (w *writeAheadLog) AppendDelete(key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appendLocked(walEntry{
		Op:   "DELETE",
		Key:  key,
		Time: time.Now().UnixNano(),
	})
}

func (w *writeAheadLog) AppendBatch(values map[string][]byte) error {
	payload, err := json.Marshal(values)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appendLocked(walEntry{Op: "BATCH", Value: payload, Time: time.Now().UnixNano()})
}

// health reports the error that made the WAL refuse writes, if any.
func (w *writeAheadLog) health() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.broken != nil {
		return fmt.Errorf("WAL is unusable after an earlier write failure, restart required: %w", w.broken)
	}
	return nil
}

// currentSize returns the number of bytes in the current WAL generation.
func (w *writeAheadLog) currentSize() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.size
}

// writeCompact writes entries to a fresh, fsynced temp file next to the WAL
// and returns its path and size. It takes no WAL lock: the live WAL is not
// touched, and the temp file belongs to the single checkpoint or recovery in
// progress.
func (w *writeAheadLog) writeCompact(entries []walEntry) (string, int64, error) {
	tmpPath := w.path + ".compact"
	// G302: same 0600 rationale as the primary WAL.
	tmp, err := os.OpenFile(tmpPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if err != nil {
		return "", 0, err
	}

	var total int64
	for i := range entries {
		n, werr := writeEntryLocked(tmp, entries[i])
		if werr != nil {
			tmp.Close()
			os.Remove(tmpPath)
			return "", 0, werr
		}
		total += int64(n)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		os.Remove(tmpPath)
		return "", 0, err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpPath)
		return "", 0, err
	}
	return tmpPath, total, nil
}

// installCompactLocked appends the WAL bytes written since offset (complete,
// self-framed entries) to the compacted file at tmpPath, then renames it over
// the WAL. The caller holds w.mu, so no append races the tail copy.
func (w *writeAheadLog) installCompactLocked(tmpPath string, total, offset int64) error {
	if tail := w.size - offset; tail > 0 {
		if err := copyWALTail(w.path, tmpPath, offset, tail); err != nil {
			os.Remove(tmpPath)
			return fmt.Errorf("failed to carry writes made during the checkpoint: %w", err)
		}
		total += tail
	} else if tail < 0 {
		os.Remove(tmpPath)
		return fmt.Errorf("WAL shrank during the checkpoint (%d < %d)", w.size, offset)
	}

	// Close the current handle before replacing it (required on Windows; safe
	// on POSIX). If anything below fails we try to reopen the original file so
	// the WAL remains writable.
	if err := w.file.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, w.path); err != nil {
		// Rename failed: reopen the original WAL so writes can continue.
		if f, rerr := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0600); rerr == nil {
			w.file = f
		}
		return err
	}

	f, err := os.OpenFile(w.path, os.O_APPEND|os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	w.file = f
	w.size = total
	w.gen++

	// Without this the rename can be lost on power failure, bringing back
	// the old WAL without the writes made since.
	if err := syncDir(filepath.Dir(w.path)); err != nil {
		return fmt.Errorf("failed to sync WAL directory: %w", err)
	}
	return nil
}

// copyWALTail appends n bytes of the WAL at path, starting at offset, to the
// file at dst and fsyncs it.
func copyWALTail(path, dst string, offset, n int64) error {
	src, err := os.Open(path) // #nosec G304 -- the engine's own WAL path
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_APPEND, 0600) // #nosec G304 -- the engine's own temp file
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, io.NewSectionReader(src, offset, n)); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func (w *writeAheadLog) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.file.Close()
}

// Truncate resets the WAL file to empty (called after recovery)
func (w *writeAheadLog) Truncate() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.file.Truncate(0); err != nil {
		return err
	}
	if _, err := w.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	w.size = 0
	w.gen++
	return nil
}

type walEntry struct {
	// BATCH stores a JSON key/value map in Value, committed as one frame.
	// PUT and DELETE retain their legacy encodings and checksum behavior.
	Op    string `json:"op"`
	Key   string `json:"key"`
	Value []byte `json:"value,omitzero"`
	Time  int64  `json:"time"`
	// Crc32 is a CRC-32/IEEE checksum covering the entry's op, key, value,
	// and time fields (everything except crc32 itself). Zero means no
	// checksum (legacy entry written before this field was introduced).
	Crc32 uint32 `json:"crc32,omitempty"`
}

// logWALTornTail records that WAL replay stopped early at a malformed tail
// entry. This is expected after a crash mid-write; entries before this point
// are recovered and atomically checkpointed into a clean WAL generation.
func (db *CobaltDB) logWALTornTail(where string, err error) {
	if db.logger != nil {
		db.logger.Warn("WAL torn tail detected, stopping replay at last good entry",
			"at", where, "err", err)
	}
}

// readWALEntryAt decodes the entry starting at offset. It returns the entry,
// its encoded size including the length prefix, and a non-empty reason when
// no well-formed entry starts there.
func readWALEntryAt(f *os.File, offset, fileSize int64) (walEntry, int64, string) {
	var entry walEntry
	if fileSize-offset < 4 {
		return entry, 0, "length prefix"
	}
	var prefix [4]byte
	if _, err := f.ReadAt(prefix[:], offset); err != nil {
		return entry, 0, "length prefix"
	}
	length := int64(prefix[0])<<24 | int64(prefix[1])<<16 | int64(prefix[2])<<8 | int64(prefix[3])
	if length <= 0 || length > maxWALEntryBytes {
		return entry, 0, "entry length out of range"
	}
	if offset+4+length > fileSize {
		return entry, 0, "entry body"
	}
	body := make([]byte, length)
	if _, err := f.ReadAt(body, offset+4); err != nil {
		return entry, 0, "entry body"
	}
	if err := json.Unmarshal(body, &entry); err != nil {
		return entry, 0, "entry decode"
	}
	return entry, 4 + length, ""
}

// findNextWALEntry scans forward from start for the next offset holding an
// entry that decodes, carries a checksum and matches it. Requiring a valid
// checksum makes a false match on arbitrary bytes practically impossible.
func findNextWALEntry(f *os.File, start, fileSize int64) (int64, bool) {
	const window = 1 << 20
	buf := make([]byte, 0, window)
	var bufStart int64
	byteAt := func(off int64) (byte, bool) {
		if off < bufStart || off >= bufStart+int64(len(buf)) {
			n := int64(window)
			if fileSize-off < n {
				n = fileSize - off
			}
			if n <= 0 {
				return 0, false
			}
			buf = buf[:n]
			if _, err := f.ReadAt(buf, off); err != nil && err != io.EOF {
				return 0, false
			}
			bufStart = off
		}
		return buf[off-bufStart], true
	}
	for off := start; off+4 < fileSize; off++ {
		// Cheap pre-checks before decoding: a plausible length prefix
		// followed by a JSON object.
		b0, _ := byteAt(off)
		if b0 != 0 {
			continue
		}
		b1, _ := byteAt(off + 1)
		b2, _ := byteAt(off + 2)
		b3, _ := byteAt(off + 3)
		length := int64(b1)<<16 | int64(b2)<<8 | int64(b3)
		if length <= 0 || length > maxWALEntryBytes || off+4+length > fileSize {
			continue
		}
		if c, ok := byteAt(off + 4); !ok || c != '{' {
			continue
		}
		entry, _, reason := readWALEntryAt(f, off, fileSize)
		if reason != "" || entry.Crc32 == 0 {
			continue
		}
		if sum, err := walChecksum(entry); err == nil && sum == entry.Crc32 {
			return off, true
		}
	}
	return 0, false
}

// WALSkipCorruptEnv, when set to "1", lets recovery skip damaged WAL entries
// that valid entries follow instead of refusing to start. Skipped entries are
// lost for good (a copy of the damaged WAL is kept as wal.log.corrupt-*).
const WALSkipCorruptEnv = "ANUBIS_WAL_SKIP_CORRUPT"

// WALCorruptEntriesSkipped reports how many damaged WAL regions the last
// recovery skipped. Non-zero means data was lost and the operator should
// inspect the wal.log.corrupt-* copy.
func (db *CobaltDB) WALCorruptEntriesSkipped() int {
	return db.walCorruptSkipped
}

func (db *CobaltDB) recoverFromWAL() error {
	// Lock ordering: acquire wal.mu first, then data.mu to avoid deadlock
	// This matches the order in Put() which does wal.Append() first, then data.mu
	db.wal.mu.Lock()
	defer db.wal.mu.Unlock()

	db.data.mu.Lock()
	defer db.data.mu.Unlock()

	info, err := db.wal.file.Stat()
	if err != nil {
		return fmt.Errorf("failed to stat WAL: %w", err)
	}
	fileSize := info.Size()

	// Read entries. A crash can leave a torn tail (a partial length prefix,
	// a truncated body, or an entry whose fsync did not complete). That is a
	// normal recovery scenario, not corruption of the whole log: every entry
	// read cleanly before the torn tail is applied to memory and then written
	// into the clean recovery checkpoint.
	//
	// A malformed entry is not necessarily the tail, though: a flipped bit in
	// a length prefix mid-log used to end replay there, and the rewrite below
	// then discarded every later entry for good. Instead, look for the next
	// entry that decodes and passes its checksum and resume from it; only when
	// none follows is the damage a torn tail.
	//
	// Skipping a damaged entry that valid entries follow is not harmless,
	// though: a lost DELETE resurrects the key and a lost raft/* record leaves
	// a silent hole in the replicated log. So mid-log damage stops startup
	// unless the operator explicitly opts in with ANUBIS_WAL_SKIP_CORRUPT=1.
	// Damage with nothing valid after it is a torn tail and is always cut off.
	allowSkip := os.Getenv(WALSkipCorruptEnv) == "1"
	midLogDamage := func(offset int64, reason string) error {
		if allowSkip {
			return nil
		}
		return fmt.Errorf("WAL %s is damaged at offset %d (%s) and valid entries follow it; "+
			"refusing to start because skipping it could resurrect deleted keys or drop replicated log entries. "+
			"Keep a copy of the file, then restore from a backup or set %s=1 to skip damaged entries",
			db.wal.path, offset, reason, WALSkipCorruptEnv)
	}
	var offset int64
	skipped := false
	for offset < fileSize {
		entry, size, reason := readWALEntryAt(db.wal.file, offset, fileSize)
		if reason != "" {
			next, ok := findNextWALEntry(db.wal.file, offset+1, fileSize)
			if !ok {
				db.logWALTornTail(reason, fmt.Errorf("offset=%d", offset))
				break
			}
			if err := midLogDamage(offset, reason); err != nil {
				return err
			}
			db.walCorruptSkipped++
			db.logger.Error("WAL corruption detected, skipping damaged bytes",
				"reason", reason, "offset", offset, "skipped_bytes", next-offset,
				"skipped_regions", db.walCorruptSkipped)
			skipped = true
			offset = next
			continue
		}
		entryOffset := offset
		offset += size

		// Entries without a checksum (zero value, written before the field
		// was introduced) are accepted for backward compatibility.
		if entry.Crc32 != 0 {
			expected, err := walChecksum(entry)
			if err != nil {
				db.logger.Warn("WAL entry checksum computation failed, skipping verification",
					"err", err, "key", entry.Key)
			} else if expected != entry.Crc32 {
				// The length prefix was read successfully, so we know exactly
				// where the next entry starts.
				skipped = true
				if _, more := findNextWALEntry(db.wal.file, offset, fileSize); !more {
					db.logWALTornTail("checksum mismatch", fmt.Errorf("offset=%d key=%q", entryOffset, entry.Key))
					break
				}
				if err := midLogDamage(entryOffset, "checksum mismatch"); err != nil {
					return err
				}
				db.walCorruptSkipped++
				db.logger.Error("WAL entry checksum mismatch — skipping corrupted entry",
					"key", entry.Key, "op", entry.Op, "offset", entryOffset,
					"expected", expected, "got", entry.Crc32,
					"skipped_regions", db.walCorruptSkipped)
				continue
			}
		}

		// Replay operation
		switch entry.Op {
		case "PUT":
			// WAL values use the same representation as the B+Tree: ciphertext
			// when encryption is enabled. Get is the single decryption boundary.
			if err := db.data.insert(entry.Key, entry.Value); err != nil {
				db.logger.Error("WAL replay: failed to reinsert key", "key", entry.Key, "err", err)
			}
		case "DELETE":
			if err := db.data.insert(entry.Key, nil); err != nil {
				db.logger.Error("WAL replay: failed to apply tombstone", "key", entry.Key, "err", err)
			}
		case "BATCH":
			var values map[string][]byte
			if err := json.Unmarshal(entry.Value, &values); err != nil {
				return fmt.Errorf("invalid WAL batch: %w", err)
			}
			if values == nil {
				return fmt.Errorf("invalid WAL batch: null mutation map")
			}
			keys := make([]string, 0, len(values))
			for key := range values {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				if err := db.data.insert(key, values[key]); err != nil {
					return fmt.Errorf("WAL batch replay: %w", err)
				}
			}
		}
	}

	// The rewrite below drops whatever recovery skipped. Keep the damaged
	// original next to it so an operator can still inspect or salvage it.
	if skipped {
		kept := fmt.Sprintf("%s.corrupt-%d", db.wal.path, time.Now().Unix())
		if err := os.Link(db.wal.path, kept); err != nil {
			db.logger.Error("Could not keep a copy of the damaged WAL", "err", err)
		} else {
			db.logger.Error("Kept a copy of the damaged WAL", "path", kept)
		}
	}

	// The WAL is CobaltDB's only durable representation: the B+Tree rebuilt
	// above exists only in memory. Never truncate the successfully replayed log,
	// or a second restart with no intervening writes would start from an empty
	// database. Instead, atomically rewrite the recovered live state as a clean
	// WAL generation. This also removes superseded entries, tombstones, and any
	// malformed/corrupt entries that recovery deliberately skipped.
	recovered := make([]walEntry, 0)
	now := time.Now().UnixNano()
	node := db.data.root
	for node != nil && !node.isLeaf {
		if len(node.children) == 0 {
			node = nil
			break
		}
		node = node.children[0]
	}
	for node != nil {
		for i, key := range node.keys {
			if node.values[i] != nil {
				recovered = append(recovered, walEntry{
					Op:    "PUT",
					Key:   key,
					Value: node.values[i],
					Time:  now,
				})
			}
		}
		node = node.next
	}
	tmpPath, total, err := db.wal.writeCompact(recovered)
	if err != nil {
		if skipped {
			return fmt.Errorf("failed to checkpoint recovered WAL: %w", err)
		}
		// A full disk must not keep an intact log from being used: everything
		// up to offset was replayed. Only a torn tail has to go, or entries
		// appended after it would be lost on the next start.
		if offset < fileSize {
			if terr := db.wal.file.Truncate(offset); terr != nil {
				return fmt.Errorf("failed to checkpoint recovered WAL: %w (truncating the torn tail: %v)", err, terr)
			}
		}
		db.wal.size = offset
		db.logger.Error("WAL could not be compacted, continuing with the existing file; check the free disk space", "err", err)
		return nil
	}
	if err := db.wal.installCompactLocked(tmpPath, total, db.wal.size); err != nil {
		return fmt.Errorf("failed to checkpoint recovered WAL: %w", err)
	}

	return nil
}

// Storage interface implementations for AnubisWatch types

// SaveSoul saves a soul to storage
func (db *CobaltDB) SaveSoul(ctx context.Context, soul *core.Soul) error {
	if err := validateResourceID(soul.ID, "soul"); err != nil {
		return err
	}
	workspaceID := soul.WorkspaceID
	if workspaceID == "" {
		workspaceID = "default"
	}
	key := fmt.Sprintf("%s/souls/%s", workspaceID, soul.ID)

	data, err := json.Marshal(soul)
	if err != nil {
		return fmt.Errorf("encode soul: %w", err)
	}

	if err := db.Put(key, data); err != nil {
		return err
	}

	// Update secondary index for O(1) GetSoulNoCtx lookup.
	// db.mu protects soulIndex + workspaceOrder from concurrent mutation
	// (e.g. parallel SaveSoul calls racing with rebuildSecondaryIndexes).
	db.mu.Lock()
	db.soulIndex[soul.ID] = workspaceID
	db.recordWorkspaceLocked(workspaceID)
	db.mu.Unlock()
	return nil
}

// GetSoul retrieves a soul by ID
func (db *CobaltDB) GetSoul(ctx context.Context, workspaceID, soulID string) (*core.Soul, error) {
	key := fmt.Sprintf("%s/souls/%s", workspaceID, soulID)
	if workspaceID == "" {
		key = fmt.Sprintf("default/souls/%s", soulID)
	}

	data, err := db.Get(key)
	if err != nil {
		return nil, err
	}

	var soul core.Soul
	if err := json.Unmarshal(data, &soul); err != nil {
		return nil, fmt.Errorf("failed to unmarshal soul: %w", err)
	}

	return &soul, nil
}

// ListSouls returns all souls in a workspace with pagination
func (db *CobaltDB) ListSouls(ctx context.Context, workspaceID string, offset, limit int) ([]*core.Soul, error) {
	prefix := fmt.Sprintf("%s/souls/", workspaceID)
	if workspaceID == "" {
		prefix = "default/souls/"
	}

	// Keys end in the soul's ID and are listed in order, so a page decodes only
	// its own souls.
	keys, err := db.List(prefix)
	if err != nil {
		return nil, err
	}
	souls := []*core.Soul{}
	for _, key := range keys[min(max(offset, 0), len(keys)):] {
		if limit > 0 && len(souls) == limit {
			break
		}
		data, err := db.Get(key)
		var notFound *core.NotFoundError
		if errors.As(err, &notFound) {
			continue // deleted since it was listed
		}
		if err != nil {
			return nil, err
		}
		var soul core.Soul
		if err := json.Unmarshal(data, &soul); err != nil {
			db.logger.Warn("failed to unmarshal soul", "err", err)
			continue
		}
		souls = append(souls, &soul)
	}
	return souls, nil
}

// DeleteSoul removes a soul
func (db *CobaltDB) DeleteSoul(ctx context.Context, workspaceID, soulID string) error {
	key := fmt.Sprintf("%s/souls/%s", workspaceID, soulID)
	if workspaceID == "" {
		key = fmt.Sprintf("default/souls/%s", soulID)
	}
	return db.Delete(key)
}

// Stats operations

// GetStats returns statistics for a workspace
// A soul without a check in the period is in TotalSouls only: it is not known
// to be down.
func (db *CobaltDB) GetStats(ctx context.Context, workspaceID string, start, end time.Time) (*core.Stats, error) {
	workspaceID = defaultWorkspace(workspaceID)
	ctx = core.ContextWithWorkspaceID(ctx, workspaceID)

	souls, err := db.ListSouls(ctx, workspaceID, 0, 0)
	if err != nil {
		return nil, err
	}

	stats := &core.Stats{TotalSouls: len(souls)}
	up, latencySumMs := 0, 0.0
	for _, soul := range souls {
		judgments, err := db.ListJudgments(ctx, soul.ID, start, end, 1)
		if err != nil {
			return nil, err
		}
		if len(judgments) == 0 {
			continue
		}
		switch judgments[0].Status {
		case core.SoulAlive:
			stats.AliveSouls++
		case core.SoulDead:
			stats.DeadSouls++
		case core.SoulDegraded:
			stats.DegradedSouls++
		}
		tallies, err := db.TallyChecks(soul.ID, []core.TimeRange{{Start: start, End: end}})
		if err != nil {
			return nil, err
		}
		stats.TotalJudgments += int64(tallies[0].Checks)
		up += tallies[0].Up
		latencySumMs += tallies[0].LatencySumMs
	}
	if stats.TotalJudgments > 0 {
		checks := float64(stats.TotalJudgments)
		stats.UptimePercent = 100 * float64(up) / checks
		stats.AvgResponseTime = core.Duration{Duration: time.Duration(latencySumMs / checks * float64(time.Millisecond))}
	}
	return stats, nil
}

// Workspace operations

// GetWorkspace retrieves a workspace by ID
func (db *CobaltDB) GetWorkspace(ctx context.Context, id string) (*core.Workspace, error) {
	data, err := db.Get("workspaces/" + id)
	if err != nil {
		return nil, err
	}
	var ws core.Workspace
	if err := json.Unmarshal(data, &ws); err != nil {
		return nil, fmt.Errorf("failed to unmarshal workspace: %w", err)
	}
	return &ws, nil
}

// ListWorkspaces returns all workspaces
func (db *CobaltDB) ListWorkspaces(ctx context.Context) ([]*core.Workspace, error) {
	results, err := db.PrefixScan("workspaces/")
	if err != nil {
		return nil, err
	}

	workspaces := make([]*core.Workspace, 0, len(results))
	for _, data := range inKeyOrder(results) {
		if data == nil {
			continue
		}
		var ws core.Workspace
		if err := json.Unmarshal(data, &ws); err != nil {
			db.logger.Warn("failed to unmarshal workspace", "err", err)
			continue
		}
		workspaces = append(workspaces, &ws)
	}
	return workspaces, nil
}

// SaveWorkspace saves a workspace
func (db *CobaltDB) SaveWorkspace(ctx context.Context, ws *core.Workspace) error {
	if err := validateResourceID(ws.ID, "workspace"); err != nil {
		return err
	}
	key := "workspaces/" + ws.ID
	data, _ := json.Marshal(ws)
	return db.Put(key, data)
}

// DeleteWorkspace removes a workspace
func (db *CobaltDB) DeleteWorkspace(ctx context.Context, id string) error {
	return db.Delete("workspaces/" + id)
}

// REST API Storage interface wrappers (without context for simpler interface)

// GetSoulNoCtx retrieves a soul by ID using O(1) index lookup (REST API compatible)
// Formerly O(n) PrefixScan(""), now O(1) via secondary index.
// db.mu.RLock pairs with the writer in SaveSoul (engine.go) and
// rebuildSecondaryIndexes — both take db.mu.Lock when mutating the map.
func (db *CobaltDB) GetSoulNoCtx(id string) (*core.Soul, error) {
	db.mu.RLock()
	workspaceID, ok := db.soulIndex[id]
	db.mu.RUnlock()
	if !ok {
		return nil, &core.NotFoundError{Entity: "soul", ID: id}
	}

	key := fmt.Sprintf("%s/souls/%s", workspaceID, id)
	data, err := db.Get(key)
	if err != nil {
		return nil, err
	}

	var soul core.Soul
	if err := json.Unmarshal(data, &soul); err != nil {
		return nil, fmt.Errorf("failed to unmarshal soul: %w", err)
	}
	return &soul, nil
}

// ListSoulsNoCtx lists souls for REST API (no context)
func (db *CobaltDB) ListSoulsNoCtx(workspace string, offset, limit int) ([]*core.Soul, error) {
	return db.ListSouls(context.Background(), workspace, offset, limit)
}

// GetJudgmentNoCtx retrieves a judgment by ID using O(1) index lookup
// Formerly O(n) PrefixScan(""), now O(1) via secondary index.
// db.mu.RLock pairs with the writer in SaveJudgment (judgments.go)
// and rebuildSecondaryIndexes — both take db.mu.Lock when mutating
// the map.
func (db *CobaltDB) GetJudgmentNoCtx(id string) (*core.Judgment, error) {
	// Look up the index key from our secondary index
	db.mu.RLock()
	idxKey, ok := db.judgmentIndex[id]
	db.mu.RUnlock()
	if db.kv != nil {
		for _, ws := range db.ListWorkspaceIDs() {
			j, err := db.GetJudgmentByID(context.Background(), ws, id)
			var missing *core.NotFoundError
			if err == nil || !errors.As(err, &missing) {
				return j, err
			}
		}
	}
	if !ok {
		return nil, &core.NotFoundError{Entity: "judgment", ID: id}
	}

	// Get the primary key from the index
	idxData, err := db.Get(idxKey)
	if err != nil {
		return nil, err
	}
	primaryKey := string(idxData)

	// Get the judgment data using the primary key
	judgmentData, err := db.Get(primaryKey)
	if err != nil {
		return nil, err
	}

	var j core.Judgment
	if err := json.Unmarshal(judgmentData, &j); err != nil {
		return nil, fmt.Errorf("failed to unmarshal judgment: %w", err)
	}
	return &j, nil
}

// ListJudgmentsNoCtx lists judgments in time range
func (db *CobaltDB) ListJudgmentsNoCtx(soulID string, start, end time.Time, limit int) ([]*core.Judgment, error) {
	workspaceID := "default"
	if soul, err := db.GetSoulNoCtx(soulID); err == nil {
		workspaceID = defaultWorkspace(soul.WorkspaceID)
	}
	ctx := core.ContextWithWorkspaceID(context.Background(), workspaceID)
	return db.ListJudgments(ctx, soulID, start, end, limit)
}

// GetChannelNoCtx retrieves a channel by ID
func (db *CobaltDB) GetChannelNoCtx(id string, workspace string) (*core.AlertChannel, error) {
	return db.GetAlertChannel(id, workspace)
}

// ListChannelsNoCtx lists channels
func (db *CobaltDB) ListChannelsNoCtx(workspace string) ([]*core.AlertChannel, error) {
	return db.ListAlertChannels(workspace)
}

// SaveChannelNoCtx saves a channel without context
func (db *CobaltDB) SaveChannelNoCtx(ch *core.AlertChannel) error {
	return db.SaveAlertChannel(ch)
}

// DeleteChannelNoCtx deletes a channel
func (db *CobaltDB) DeleteChannelNoCtx(id string, workspace string) error {
	return db.DeleteAlertChannel(id, workspace)
}

// GetRuleNoCtx retrieves a rule by ID
func (db *CobaltDB) GetRuleNoCtx(id string, workspace string) (*core.AlertRule, error) {
	return db.GetAlertRule(id, workspace)
}

// ListRulesNoCtx lists rules
func (db *CobaltDB) ListRulesNoCtx(workspace string) ([]*core.AlertRule, error) {
	return db.ListAlertRules(workspace)
}

// SaveRuleNoCtx saves a rule without context
func (db *CobaltDB) SaveRuleNoCtx(rule *core.AlertRule) error {
	return db.SaveAlertRule(rule)
}

// DeleteRuleNoCtx deletes a rule
func (db *CobaltDB) DeleteRuleNoCtx(id string, workspace string) error {
	return db.DeleteAlertRule(id, workspace)
}

// GetWorkspaceNoCtx retrieves a workspace
func (db *CobaltDB) GetWorkspaceNoCtx(id string) (*core.Workspace, error) {
	return db.GetWorkspace(context.Background(), id)
}

// ListWorkspacesNoCtx lists workspaces
func (db *CobaltDB) ListWorkspacesNoCtx() ([]*core.Workspace, error) {
	return db.ListWorkspaces(context.Background())
}

// SaveWorkspaceNoCtx saves a workspace
func (db *CobaltDB) SaveWorkspaceNoCtx(ws *core.Workspace) error {
	return db.SaveWorkspace(context.Background(), ws)
}

// DeleteWorkspaceNoCtx deletes a workspace
func (db *CobaltDB) DeleteWorkspaceNoCtx(id string) error {
	return db.DeleteWorkspace(context.Background(), id)
}

// GetStatsNoCtx gets stats without context
func (db *CobaltDB) GetStatsNoCtx(workspace string, start, end time.Time) (*core.Stats, error) {
	return db.GetStats(context.Background(), workspace, start, end)
}

// GetSoulJudgments retrieves recent judgments for a soul (for status page)
func (db *CobaltDB) GetSoulJudgments(soulID string, limit int) ([]core.Judgment, error) {
	workspaceID := "default"
	if soul, err := db.GetSoulNoCtx(soulID); err == nil {
		workspaceID = defaultWorkspace(soul.WorkspaceID)
	}

	if limit > 0 {
		// Decoding months of checks to show the last one made every view of a
		// status page slow.
		recent, err := db.ListJudgments(core.ContextWithWorkspaceID(context.Background(), workspaceID), soulID, time.Time{}, time.Now().Add(24*time.Hour), limit)
		if err != nil {
			return nil, err
		}
		if len(recent) == limit {
			judgments := make([]core.Judgment, limit)
			for i, j := range recent {
				judgments[i] = *j
			}
			return judgments, nil
		}
	}

	keyPrefix := fmt.Sprintf("%s/judgments/%s/", workspaceID, soulID)
	results, err := db.PrefixScan(keyPrefix)
	if err != nil {
		return nil, err
	}

	judgments := make([]core.Judgment, 0, len(results))
	for _, data := range results {
		if data == nil {
			continue
		}
		var judgment core.Judgment
		if err := json.Unmarshal(data, &judgment); err != nil {
			db.logger.Warn("failed to unmarshal judgment", "err", err)
			continue
		}
		judgments = append(judgments, judgment)
	}

	sort.Slice(judgments, func(i, j int) bool {
		return judgments[i].Timestamp.After(judgments[j].Timestamp)
	})

	if limit > 0 && len(judgments) > limit {
		judgments = judgments[:limit]
	}

	return judgments, nil
}

// StatusPage NoCtx wrappers

func (db *CobaltDB) GetStatusPageNoCtx(id string) (*core.StatusPage, error) {
	return db.GetStatusPage(id)
}

func (db *CobaltDB) ListStatusPagesNoCtx() ([]*core.StatusPage, error) {
	return db.ListStatusPages()
}

func (db *CobaltDB) SaveStatusPageNoCtx(page *core.StatusPage) error {
	return db.SaveStatusPage(page)
}

func (db *CobaltDB) DeleteStatusPageNoCtx(id string) error {
	return db.DeleteStatusPage(id)
}

func (db *CobaltDB) SaveDashboardNoCtx(dashboard *core.CustomDashboard) error {
	return db.SaveDashboard(dashboard)
}

func (db *CobaltDB) GetDashboardNoCtx(id string) (*core.CustomDashboard, error) {
	return db.GetDashboard(id)
}

func (db *CobaltDB) ListDashboardsNoCtx() ([]*core.CustomDashboard, error) {
	return db.ListDashboards()
}

func (db *CobaltDB) DeleteDashboardNoCtx(id string) error {
	return db.DeleteDashboard(id)
}

// rebuildSecondaryIndexes scans all existing data and populates the secondary
// indexes for O(1) lookups by ID. This is called once at startup.
func (db *CobaltDB) rebuildSecondaryIndexes() error {
	if db.kv != nil {
		return db.rebuildBackendIndexes()
	}
	db.mu.Lock()
	defer db.mu.Unlock()

	// Scan all keys and populate indexes based on key prefixes
	results, err := db.data.scanAllNodes()
	if err != nil {
		return fmt.Errorf("failed to scan all keys: %w", err)
	}

	for key := range results {
		// Parse key format: "workspaceID/<type>/resourceID[/...]"
		parts := strings.SplitN(key, "/", 3)
		if len(parts) < 2 {
			continue
		}
		workspaceID := parts[0]

		// Track every workspace we encounter so cross-workspace queries
		// (ListStatusPages, ListDashboards, retention, GetStorageStats)
		// don't need PrefixScan("").
		db.recordWorkspaceLocked(workspaceID)

		// Some keys (workspaces, system, raft) don't have a resourceID
		// after the type; the length-3 split yields the whole tail, which
		// is fine for the index — we just won't index them below.
		if len(parts) < 3 {
			continue
		}
		resourceType := parts[1]
		resourceID := parts[2]

		switch resourceType {
		case "souls":
			db.soulIndex[resourceID] = workspaceID
		case "judgment-idx":
			// Store judgmentID -> indexKey for O(1) lookup
			db.judgmentIndex[resourceID] = key
		case "channels":
			db.channelIndex[resourceID] = workspaceID
		case "rules":
			db.ruleIndex[resourceID] = workspaceID
		case "journeys":
			db.journeyIndex[resourceID] = workspaceID
		case "alerts":
			// alerts/<channel|rule|event|incident>/<id>[/...]
			// The third path segment tells us which sub-index to populate.
			subParts := strings.SplitN(resourceID, "/", 2)
			subType := subParts[0]
			subID := ""
			if len(subParts) == 2 {
				subID = subParts[1]
			}
			switch subType {
			case "channels":
				db.channelIndex[subID] = workspaceID
			case "rules":
				db.ruleIndex[subID] = workspaceID
			case "incidents":
				db.incidentIndex[subID] = workspaceID
			case "events":
				// events use a composite key: {soulID}/{tsNanos}/{eventID}
				if subID != "" {
					eventParts := strings.SplitN(subID, "/", 3)
					if len(eventParts) == 3 {
						db.alertEventIndex[eventParts[2]] = workspaceID
					}
				}
			}
		case "statuspages":
			// Skip statuspages/subscriptions/* — those are nested
			// resources of a status page, not a status page themselves.
			if !strings.HasPrefix(resourceID, "subscriptions/") {
				db.statusPageIndex[resourceID] = workspaceID
			}
		case "dashboards":
			db.dashboardIndex[resourceID] = workspaceID
		case "maintenance":
			db.maintenanceIndex[resourceID] = workspaceID
		}
	}

	return nil
}

// indexedKinds are the kinds of record found by ID through an in-memory index.
var indexedKinds = map[string]bool{
	"souls": true, "channels": true, "rules": true, "journeys": true, "alerts": true,
	"statuspages": true, "dashboards": true, "maintenance": true,
}

// rebuildBackendIndexes fills the in-memory indexes. It steps over the check
// results and summaries, nearly all of the data, without reading them.
func (db *CobaltDB) rebuildBackendIndexes() error {
	// Whoever stores a record meanwhile adds it to the indexes afterwards.
	db.mu.Lock()
	defer db.mu.Unlock()
	fresh := newStore(db.path, nil, db.logger)
	fresh.kv = db.kv
	for next, more := "", true; more; {
		more = false
		err := db.kv.scan(next, "", true, func(key string, _ []byte) bool {
			parts := strings.SplitN(key, "/", 3)
			if len(parts) < 2 {
				return true
			}
			fresh.recordWorkspaceLocked(parts[0])
			if len(parts) < 3 {
				return true
			}
			if indexedKinds[parts[1]] {
				fresh.updateIndexForSet(key)
				return true
			}
			next, more = prefixEnd(parts[0]+"/"+parts[1]+"/"), true
			return false
		})
		if err != nil {
			return err
		}
	}
	db.soulIndex, db.channelIndex, db.ruleIndex = fresh.soulIndex, fresh.channelIndex, fresh.ruleIndex
	db.journeyIndex, db.incidentIndex, db.alertEventIndex = fresh.journeyIndex, fresh.incidentIndex, fresh.alertEventIndex
	db.statusPageIndex, db.dashboardIndex, db.maintenanceIndex = fresh.statusPageIndex, fresh.dashboardIndex, fresh.maintenanceIndex
	db.workspaceIndex, db.workspaceOrder = fresh.workspaceIndex, fresh.workspaceOrder
	return nil
}

// recordWorkspaceLocked records a workspace in workspaceIndex/workspaceOrder
// preserving first-seen order. Caller must hold db.mu.
func (db *CobaltDB) recordWorkspaceLocked(workspaceID string) {
	if workspaceID == "" {
		return
	}
	if _, ok := db.workspaceIndex[workspaceID]; ok {
		return
	}
	db.workspaceIndex[workspaceID] = struct{}{}
	db.workspaceOrder = append(db.workspaceOrder, workspaceID)
}

// ListWorkspaceIDs returns the known workspace IDs in first-seen order.
// Callers that previously did PrefixScan("") can iterate these instead
// and run a per-workspace PrefixScan, reducing the scan from O(totalKeys)
// to O(totalKeys) but partitioned into smaller, cache-friendly chunks
// (and skipping keys from unrelated resources entirely).
func (db *CobaltDB) ListWorkspaceIDs() []string {
	db.mu.RLock()
	defer db.mu.RUnlock()
	out := make([]string, len(db.workspaceOrder))
	copy(out, db.workspaceOrder)
	return out
}

// inKeyOrder yields scanned records by key. IDs begin with the time they were
// made, so lists come oldest first instead of in a new order on each call.
func inKeyOrder(records map[string][]byte) iter.Seq2[string, []byte] {
	return func(yield func(string, []byte) bool) {
		for _, key := range slices.Sorted(maps.Keys(records)) {
			if !yield(key, records[key]) {
				return
			}
		}
	}
}
