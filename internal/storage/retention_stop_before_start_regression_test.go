package storage

import (
	"bytes"
	"log/slog"
	"testing"
	"testing/synctest"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func TestRetentionStopBeforeStart(t *testing.T) {
	run := func(mode string) bool {
		var cleaned bool
		db, err := NewEngine(core.StorageConfig{Path: t.TempDir()}, slog.New(slog.DiscardHandler))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		synctest.Test(t, func(t *testing.T) {
			var logs bytes.Buffer
			m := NewRetentionManager(db, core.RetentionConfig{Day: "unlimited"}, "", slog.New(slog.NewTextHandler(&logs, nil)))
			if mode == "stop" || mode == "twice" {
				m.Stop()
			}
			if mode == "twice" {
				m.Stop()
			}
			m.Start()
			if mode != "active" {
				m.Start()
			}
			synctest.Wait()
			m.Stop()
			cleaned = bytes.Contains(logs.Bytes(), []byte("starting retention cleanup"))
		})
		return cleaned
	}
	for _, tc := range []struct {
		input string
		want  bool
	}{
		{"active", true},
		{"stop", false},
		{"twice", false},
		{"repeat", true},
	} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
