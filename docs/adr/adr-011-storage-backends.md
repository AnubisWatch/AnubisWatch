# ADR-011: Exchangeable storage backends, SQLite first

**Status:** Accepted, SQLite experimental
**Date:** 2026-12-29

## Context

The built-in engine ([ADR-002](adr-002-storage-engine.md)) holds all data in
memory and replays its log at every start. 500,000 records of 450 bytes took
597 MB of memory and 4.9 s to open. Memory therefore grows with monitors and history.

The CobaltDB project, a disk-based SQL database in Go by the same author, is the
intended store in the long run, but is not ready for that yet.

## Decision

- Everything the store needs from a database is the `backend` interface
  in `internal/storage/backend.go`: ordered text keys and opaque values, with
  get, atomic durable write, ordered scan, maintenance, health and close.
  Encryption, indexes, retention and replication stay above it.
- The first implementation is SQLite through `modernc.org/sqlite`, which is pure Go:
  the binary stays static and builds for every released platform.
- `TestBackends` states what an engine must do, for all engines alike.
- The engine is chosen by `storage.engine`. Data is converted at start in
  both directions, and the previous file is kept.
- Records stay key-value pairs. A relational schema would tie the code to one
  database and change replication, snapshots and backups at the same time.

## Consequences

- On the same 500,000 records SQLite used 45 MB and opened at once. A single
  durable write took the same 9.2 ms, a read 17 µs instead of 1.4 µs, and 1000
  records in a row 1.2 ms instead of 0.6 ms.
- The binary grows by about 6 MB, with one more direct dependency to keep up to date.
- CobaltDB joins by implementing the interface, being added to `TestBackends`
  and getting its own conversion.
- SQLite becomes the default only after it has run in a cluster and on a real
  server for some time.
