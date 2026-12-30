package storage

import (
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// backend is everything the store needs from a database: ordered keys and
// opaque values. Records, indexes, encryption and retention are built on top,
// so another database takes part by implementing these methods and passing
// TestBackends.
//
// The built-in engine (wal.log and the in-memory B+Tree) predates this
// interface and is used directly by CobaltDB when its kv field is nil.
type backend interface {
	// get returns a key's value, or false when there is none.
	get(key string) ([]byte, bool, error)
	// write stores all values, or none of them, and returns once they are on
	// the disk. A nil value deletes its key.
	write(values map[string][]byte) error
	// scan calls fn for each key in [start, end) in byte order, as of one
	// moment; an empty end means no upper bound. Values are nil when keysOnly
	// is set. It stops when fn returns false. fn must not use the backend.
	scan(start, end string, keysOnly bool, fn func(key string, value []byte) bool) error
	// capture fixes the present state for reading while writes go on. It is
	// quick, whatever the size of the store.
	capture() (backendCapture, error)
	// maintain gives unused disk space back; it is called now and then.
	maintain() error
	health() error
	close() error
}

// backendCapture is a store's content as of one moment. scan works like the
// backend's own.
type backendCapture interface {
	scan(start, end string, keysOnly bool, fn func(key string, value []byte) bool) error
	close() error
}

const (
	walFile    = "wal.log"
	sqliteFile = "anubis.db"

	// The data as it was before the last change of engine.
	walKept    = walFile + ".before-sqlite"
	sqliteKept = sqliteFile + ".before-feather"

	// StorageEngineEnv selects the engine when the configuration does not.
	StorageEngineEnv = "ANUBIS_STORAGE_ENGINE"
)

// convertBatch bounds what one transaction of a conversion holds in memory.
const convertBatch = 4 << 20

// liveEngine says which engine's data the directory holds, or "" when it is
// new. wal.log decides: a conversion to SQLite finishes by moving it away, so
// while it is there an anubis.db is an unfinished copy.
func liveEngine(dir string) (string, error) {
	info, err := os.Lstat(filepath.Join(dir, walFile))
	guarded := err == nil && info.IsDir()
	if err == nil && !guarded {
		return core.StorageEngineFeather, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if _, err := os.Lstat(filepath.Join(dir, sqliteFile)); err == nil {
		return core.StorageEngineSQLite, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if guarded {
		return "", fmt.Errorf("%s is missing from %s, but %s says that the data is in it; "+
			"put the file back or restore a backup into an empty directory", sqliteFile, dir, walFile)
	}
	return "", nil
}

// chooseEngine returns the engine to open. One that is not named never
// converts anything: a command run without the server's configuration must
// open the data as it is.
func chooseEngine(config core.StorageConfig) (want, live string, err error) {
	live, err = liveEngine(config.Path)
	if err != nil {
		return "", "", fmt.Errorf("inspect data directory: %w", err)
	}
	want = config.Engine
	if want == "" {
		want = os.Getenv(StorageEngineEnv)
	}
	switch want {
	case core.StorageEngineFeather, core.StorageEngineSQLite:
		return want, live, nil
	case "":
		if live == "" {
			return core.StorageEngineFeather, live, nil
		}
		return live, live, nil
	}
	return "", "", fmt.Errorf("unknown storage engine %q; use %q or %q", want, core.StorageEngineFeather, core.StorageEngineSQLite)
}

// convertToSQLite copies the built-in engine's records into anubis.db and then
// moves wal.log out of the way. Until that move the old data stays in use.
func convertToSQLite(config core.StorageConfig, logger *slog.Logger) error {
	dir := config.Path
	old, err := openFeather(config, logger)
	if err != nil {
		return fmt.Errorf("open the current data: %w", err)
	}
	defer old.closeFiles()

	tmp := filepath.Join(dir, sqliteFile+".tmp")
	if err := removeSQLite(tmp); err != nil {
		return err
	}
	defer func() { _ = removeSQLite(tmp) }()
	kv, err := openSQLite(tmp)
	if err != nil {
		return err
	}
	copied, err := copyRecords(kv, old.eachStored)
	if err == nil {
		var found int
		err = kv.scan("", "", true, func(string, []byte) bool { found++; return true })
		if err == nil && found != copied {
			err = fmt.Errorf("%d of %d records arrived", found, copied)
		}
	}
	if cerr := kv.close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	old.closeFiles()

	target := filepath.Join(dir, sqliteFile)
	if err := removeSQLite(target); err != nil {
		return err
	}
	if err := syncFile(tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, target); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(dir, walFile), filepath.Join(dir, walKept)); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	logger.Info("Storage converted to SQLite", "records", copied, "previous_data", filepath.Join(dir, walKept))
	return nil
}

// convertToFeather is the way back.
func convertToFeather(config core.StorageConfig, logger *slog.Logger) error {
	dir := config.Path
	kv, err := openSQLite(filepath.Join(dir, sqliteFile))
	if err != nil {
		return fmt.Errorf("open the current data: %w", err)
	}
	wal := &writeAheadLog{path: filepath.Join(dir, walFile)}
	var entries []walEntry
	err = kv.scan("", "", false, func(key string, value []byte) bool {
		entries = append(entries, walEntry{Op: "PUT", Key: key, Value: value})
		return true
	})
	if cerr := kv.close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	tmp, _, err := wal.writeCompact(entries)
	if err != nil {
		return err
	}
	if err := removeOldEngineGuard(dir); err != nil {
		return err
	}
	if err := os.Rename(tmp, wal.path); err != nil {
		return err
	}
	if err := syncDir(dir); err != nil {
		return err
	}
	kept := filepath.Join(dir, sqliteKept)
	if err := removeSQLite(kept); err != nil {
		return err
	}
	if err := os.Rename(filepath.Join(dir, sqliteFile), kept); err != nil {
		return err
	}
	logger.Info("Storage converted to the built-in engine", "records", len(entries), "previous_data", kept)
	return syncDir(dir)
}

// copyRecords writes what each yields into kv and returns how many there were.
func copyRecords(kv backend, each func(fn func(key string, value []byte) error) error) (int, error) {
	batch, size, copied := make(map[string][]byte), 0, 0
	err := each(func(key string, value []byte) error {
		batch[key] = value
		size += len(key) + len(value)
		copied++
		if size < convertBatch {
			return nil
		}
		err := kv.write(batch)
		batch, size = make(map[string][]byte), 0
		return err
	})
	if err == nil {
		err = kv.write(batch)
	}
	return copied, err
}

// Versions before the choice of engine know only wal.log, and would start with
// an empty store where it is missing. They fail on a directory of that name.
func writeOldEngineGuard(dir string) error {
	guard := filepath.Join(dir, walFile)
	if err := os.Mkdir(guard, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	note := "The data of this server is in ../" + sqliteFile + ".\n" +
		"This directory keeps older versions, which do not know that file, from starting without data.\n"
	return os.WriteFile(filepath.Join(guard, "README"), []byte(note), 0600)
}

func removeOldEngineGuard(dir string) error {
	guard := filepath.Join(dir, walFile)
	if err := os.Remove(filepath.Join(guard, "README")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(guard); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func syncFile(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// prefixEnd returns the smallest key above every key with the prefix, or ""
// when there is none.
func prefixEnd(prefix string) string {
	end := []byte(prefix)
	for i := len(end) - 1; i >= 0; i-- {
		if end[i] < 0xff {
			end[i]++
			return string(end[:i+1])
		}
	}
	return ""
}
