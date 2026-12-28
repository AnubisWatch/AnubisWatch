package main

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/cluster"
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/storage"
)

// A journey step may extract up to 1 MiB of a response, and a run records it
// twice. Such a run does not fit in a Raft log entry; the judgments queued
// after it must still reach the log.
func TestOversizedJourneyRunDoesNotBlockReplication(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tc := range []struct {
		name      string
		extracted int
		wantRun   bool
	}{
		{"control: a run that fits", 20 << 10, true},
		{"a run that does not fit", 300 << 10, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, err := storage.NewEngine(core.StorageConfig{Path: t.TempDir()}, logger)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			log := storage.NewCobaltDBLogStore(db)
			index := uint64(0)
			var keys []string
			// What the leader does with a proposal: encode it, store it.
			b := cluster.NewBatcher(func(cmd core.FSMCommand, _ time.Duration) (uint64, uint64, error) {
				data, err := json.Marshal(cmd)
				if err != nil {
					return 0, 0, err
				}
				if err := log.StoreLog(&core.RaftLogEntry{Index: index + 1, Term: 1, Type: core.LogCommand, Data: data}); err != nil {
					return 0, 0, err
				}
				index++
				var batch []core.FSMCommand
				if err := json.Unmarshal(cmd.Value, &batch); err != nil {
					return 0, 0, err
				}
				for _, c := range batch {
					keys = append(keys, c.Key)
				}
				return index, 1, nil
			}, time.Hour, logger)

			value := strings.Repeat("x", tc.extracted)
			run := &core.JourneyRun{
				ID: "run", JourneyID: "j", WorkspaceID: "default", StartedAt: 1,
				Variables: map[string]string{"v": value},
				Steps:     []core.JourneyStepResult{{Name: "s", Extracted: map[string]string{"v": value}}},
			}
			data, err := json.Marshal(run)
			if err != nil {
				t.Fatal(err)
			}
			b.Enqueue(core.FSMCommand{Op: core.FSMSet, Key: journeyRunKey(run), Value: data})
			b.Enqueue(core.FSMCommand{Op: core.FSMSet, Key: "judgment", Value: []byte("{}")})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			b.Stop(ctx) // flushes everything that can be flushed

			got := strings.Join(keys, " ")
			if !strings.Contains(got, "judgment") {
				t.Errorf("the judgment behind the run was not replicated; log holds %q, %d still queued", got, b.Pending())
			}
			if hasRun := strings.Contains(got, "journey-runs"); hasRun != tc.wantRun {
				t.Errorf("run in the log = %v, want %v", hasRun, tc.wantRun)
			}
		})
	}
}
