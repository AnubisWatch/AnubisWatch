package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite" // pure Go: the binary stays static on every platform
)

// sqliteBackend keeps the records in one SQLite table, on disk, with a bounded
// page cache.
type sqliteBackend struct {
	writer *sql.DB // one connection: writes are serial
	reader *sql.DB
}

// The store is called without a context, and none of its work is abandoned
// halfway.
var background = context.Background()

const (
	sqliteReaders = 4
	// Pages given back per maintenance run; a large deletion is returned over
	// several, so that writes are not held up for long.
	sqliteVacuumPages = 4096
)

func openSQLite(path string) (*sqliteBackend, error) {
	// SQLite gives its -wal and -shm files the mode of the database file.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open database: %w", err)
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	abs = filepath.ToSlash(abs)
	if !strings.HasPrefix(abs, "/") {
		abs = "/" + abs // file:///C:/...
	}
	open := func(conns int, pragmas ...string) (*sql.DB, error) {
		query := url.Values{"_txlock": {"immediate"}, "_pragma": pragmas}
		db, err := sql.Open("sqlite", (&url.URL{Scheme: "file", Path: abs, RawQuery: query.Encode()}).String())
		if err != nil {
			return nil, err
		}
		db.SetMaxOpenConns(conns)
		db.SetMaxIdleConns(conns)
		return db, nil
	}
	b := &sqliteBackend{}
	// FULL syncs every commit: what was acknowledged survives a power cut.
	b.writer, err = open(1, "busy_timeout(10000)", "auto_vacuum(incremental)", "journal_mode(wal)", "synchronous(full)", "cache_size(-8000)")
	if err != nil {
		return nil, err
	}
	if _, err = b.writer.ExecContext(background, "CREATE TABLE IF NOT EXISTS kv (k TEXT PRIMARY KEY, v BLOB NOT NULL) WITHOUT ROWID"); err == nil {
		b.reader, err = open(sqliteReaders, "busy_timeout(10000)", "query_only(true)", "cache_size(-4000)")
	}
	if err != nil {
		_ = b.writer.Close()
		return nil, fmt.Errorf("open database %s: %w", path, err)
	}
	return b, nil
}

func (b *sqliteBackend) get(key string) ([]byte, bool, error) {
	var value []byte
	err := b.reader.QueryRowContext(background, "SELECT v FROM kv WHERE k = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return nonNil(value), true, nil
}

func (b *sqliteBackend) write(values map[string][]byte) error {
	if len(values) == 0 {
		return nil
	}
	tx, err := b.writer.BeginTx(background, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	put, err := tx.PrepareContext(background, "INSERT INTO kv (k, v) VALUES (?, ?) ON CONFLICT (k) DO UPDATE SET v = excluded.v")
	if err != nil {
		return err
	}
	defer put.Close()
	remove, err := tx.PrepareContext(background, "DELETE FROM kv WHERE k = ?")
	if err != nil {
		return err
	}
	defer remove.Close()
	for key, value := range values {
		if value == nil {
			_, err = remove.ExecContext(background, key)
		} else {
			_, err = put.ExecContext(background, key, value)
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (b *sqliteBackend) scan(start, end string, keysOnly bool, fn func(key string, value []byte) bool) error {
	return sqliteScan(b.reader, start, end, keysOnly, fn)
}

type sqliteCapture struct{ tx *sql.Tx }

func (b *sqliteBackend) capture() (backendCapture, error) {
	// ReadOnly begins without the write lock that _txlock asks for.
	tx, err := b.reader.BeginTx(background, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	// The transaction sees the state of its first read, not of its beginning.
	var one int
	if err := tx.QueryRowContext(background, "SELECT count(*) FROM (SELECT 1 FROM kv LIMIT 1)").Scan(&one); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return sqliteCapture{tx}, nil
}

func (c sqliteCapture) scan(start, end string, keysOnly bool, fn func(key string, value []byte) bool) error {
	return sqliteScan(c.tx, start, end, keysOnly, fn)
}

func (c sqliteCapture) close() error { return c.tx.Rollback() }

func sqliteScan(from interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}, start, end string, keysOnly bool, fn func(key string, value []byte) bool) error {
	columns := "k, v"
	if keysOnly {
		columns = "k, NULL"
	}
	query, args := "SELECT "+columns+" FROM kv WHERE k >= ?", []any{start}
	if end != "" {
		query, args = query+" AND k < ?", append(args, end)
	}
	rows, err := from.QueryContext(background, query+" ORDER BY k", args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		var value []byte
		if err := rows.Scan(&key, &value); err != nil {
			return err
		}
		if !keysOnly {
			value = nonNil(value)
		}
		if !fn(key, value) {
			return nil
		}
	}
	return rows.Err()
}

func (b *sqliteBackend) maintain() error {
	var free, pages int
	if err := b.writer.QueryRowContext(background, "PRAGMA freelist_count").Scan(&free); err != nil {
		return err
	}
	if err := b.writer.QueryRowContext(background, "PRAGMA page_count").Scan(&pages); err != nil {
		return err
	}
	// Some free pages are normal: retention empties them, new checks fill them.
	if free < sqliteVacuumPages || free < pages/4 {
		return nil
	}
	rows, err := b.writer.QueryContext(background, fmt.Sprintf("PRAGMA incremental_vacuum(%d)", sqliteVacuumPages))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() { // each step frees a page
	}
	return rows.Err()
}

func (b *sqliteBackend) health() error {
	var one int
	return b.reader.QueryRowContext(background, "SELECT count(*) FROM (SELECT 1 FROM kv LIMIT 1)").Scan(&one)
}

func (b *sqliteBackend) close() error {
	// The writer goes last: closing the last connection empties the -wal file.
	return errors.Join(b.reader.Close(), b.writer.Close())
}

// removeSQLite deletes a database together with its side files.
func removeSQLite(path string) error {
	for _, name := range []string{path, path + "-wal", path + "-shm", path + "-journal"} {
		if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// nonNil keeps an empty value apart from a missing one.
func nonNil(value []byte) []byte {
	if value == nil {
		return []byte{}
	}
	return value
}
