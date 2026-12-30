package backup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

func encodeTestBackup(checks int) *Backup {
	b := &Backup{
		Version: "1.1", CreatedAt: time.Date(2026, 12, 29, 1, 2, 3, 4, time.UTC), BackupType: "full", Checksum: "c", Signature: "s",
		Metadata: BackupMetadata{Souls: 1, CustomFields: map[string]string{"b": "<&>", "a": "ü\u2028"}},
		Data: BackupData{
			Workspaces:   []*core.Workspace{{ID: "w", Name: "<b>"}, nil},
			Souls:        []*core.Soul{{ID: "shop", Name: "Shop & <more>"}},
			AlertRules:   []*core.AlertRule{},
			SystemConfig: map[string]json.RawMessage{"z": json.RawMessage(`{ "a" : [1, 2] }`), "a": json.RawMessage(`null`)},
			Records:      map[string][]byte{"b/<x>": []byte("\x00\xff"), "a": nil, "c": {}, "ü\xff\"": []byte("v")},
			Auth:         json.RawMessage(`{"users": {}}`),
		},
	}
	for i := range checks {
		b.Data.Judgments = append(b.Data.Judgments, &core.Judgment{ID: fmt.Sprint(i), SoulID: "shop", Message: "<down> & out", Timestamp: b.CreatedAt})
	}
	return b
}

// Old archives carry checksums and signatures over the bytes of encoding/json,
// so writing them piece by piece must give the same ones.
func TestEncodeBackupMatchesEncodingJSON(t *testing.T) {
	withNil := encodeTestBackup(1)
	withNil.Data.Judgments = append(withNil.Data.Judgments, nil)
	noLists := encodeTestBackup(0)
	noLists.Data.Judgments, noLists.Data.Records = []*core.Judgment{}, map[string][]byte{}
	for name, b := range map[string]*Backup{
		"empty": {}, "full": encodeTestBackup(3), "nil check": withNil, "empty lists": noLists,
	} {
		for _, indent := range []bool{false, true} {
			want, err := json.Marshal(b)
			if indent {
				want, err = json.MarshalIndent(b, "", "  ")
			}
			if err != nil {
				t.Fatal(err)
			}
			var got bytes.Buffer
			if err := encodeBackup(&got, b, indent); err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got.Bytes(), want) {
				t.Errorf("%s, indent %v:\nEXPECTED: %s\nACTUAL:   %s", name, indent, want, got.Bytes())
			}
		}
	}

	broken := encodeTestBackup(1)
	broken.Data.SystemConfig["z"] = json.RawMessage(`{`)
	if err := encodeBackup(io.Discard, broken, false); err == nil {
		t.Error("a value that is not JSON gave no error")
	}
}

type heapPeak struct{ max uint64 }

func (p *heapPeak) Write(b []byte) (int, error) {
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	p.max = max(p.max, m.HeapAlloc)
	return len(b), nil
}

// The whole archive was built in memory, once for each of checksum, signature
// and file.
func TestEncodeBackupHoldsNoCopyOfTheArchive(t *testing.T) {
	b := encodeTestBackup(20000)
	size, err := json.Marshal(b)
	if err != nil {
		t.Fatal(err)
	}
	total := uint64(len(size))
	size = nil
	runtime.GC()
	var before runtime.MemStats
	runtime.ReadMemStats(&before)
	peak := &heapPeak{}
	if err := encodeBackup(peak, b, false); err != nil {
		t.Fatal(err)
	}
	if used := int64(peak.max) - int64(before.HeapAlloc); used > int64(total/4) { // #nosec G115 -- heap sizes
		t.Errorf("EXPECTED: far below the archive's %d bytes ACTUAL: %d", total, used)
	}
}
