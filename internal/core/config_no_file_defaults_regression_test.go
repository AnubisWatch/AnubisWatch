package core

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A server without a config file must run with the same defaults as one with
// an empty file. Its retention and compaction periods used to stay zero, which
// means "never": judgments and summaries grew without limit.
func TestDefaultConfigFromEnvHasTheDefaultsOfAnEmptyFile(t *testing.T) {
	t.Setenv("ANUBIS_DATA_DIR", t.TempDir())
	path := filepath.Join(t.TempDir(), "anubis.json")
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	fromFile, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	// Control: the documented 90 days apply with a file.
	if got := fromFile.Storage.TimeSeries.Retention.Raw.Duration.Hours(); got != 90*24 {
		t.Fatalf("raw retention with a file = %vh, want 90 days", got)
	}

	noFile, err := DefaultConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := noFile.Storage.TimeSeries, fromFile.Storage.TimeSeries; !reflect.DeepEqual(got, want) {
		t.Errorf("time series settings without a file = %+v\nwant %+v", got, want)
	}
	if got, want := noFile.Necropolis.Raft, fromFile.Necropolis.Raft; !reflect.DeepEqual(got, want) {
		t.Errorf("raft settings without a file = %+v\nwant %+v", got, want)
	}
	// Discovery stays off: it was never on without a file, and it refuses to
	// start without a cluster secret.
	if got := noFile.Necropolis.Discovery.Mode; got != "manual" {
		t.Errorf("discovery without a file = %q, want manual", got)
	}
}
