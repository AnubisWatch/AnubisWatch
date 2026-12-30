package cluster

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// A batch the log refuses for its size used to be put back and sent again
// forever. One oversized record (a journey run that extracted most of a large
// response, say) then held up every judgment and incident queued behind it.
func TestBatcherDropsOnlyTheRecordTheLogCannotHold(t *testing.T) {
	const limit = 1000
	for _, tc := range []struct {
		name   string
		reject error
	}{
		{"on the leader", &core.RecordTooLargeError{Limit: limit}},
		{"forwarded to the leader", &core.RaftError{Code: core.ErrRecordTooLarge}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stored []string
			b := NewBatcher(func(cmd core.FSMCommand, _ time.Duration) (uint64, uint64, error) {
				if len(cmd.Value) > limit {
					return 0, 0, tc.reject
				}
				var batch []core.FSMCommand
				if err := json.Unmarshal(cmd.Value, &batch); err != nil {
					t.Fatal(err)
				}
				for _, c := range batch {
					stored = append(stored, c.Key)
				}
				return 0, 0, nil
			}, time.Hour, newTestLogger())
			for _, key := range []string{"a", "b", "big", "c", "d"} {
				cmd := core.FSMCommand{Op: core.FSMSet, Key: key}
				if key == "big" {
					cmd.Value = make([]byte, 2*limit)
				}
				b.Enqueue(cmd)
			}
			for i := 0; i < 20 && b.Pending() > 0; i++ {
				if err := b.flushOnce(); err != nil {
					t.Fatalf("flush %d: %v (%d still queued)", i, err, b.Pending())
				}
			}
			if want := []string{"a", "b", "c", "d"}; !slices.Equal(stored, want) {
				t.Errorf("stored %v, want %v", stored, want)
			}
			if got := b.DroppedTotal(); got != 1 {
				t.Errorf("DroppedTotal = %d, want 1", got)
			}
		})
	}

	t.Run("control: other failures keep every record", func(t *testing.T) {
		b := NewBatcher(func(core.FSMCommand, time.Duration) (uint64, uint64, error) {
			return 0, 0, errors.New("no leader")
		}, time.Hour, newTestLogger())
		b.Enqueue(core.FSMCommand{Key: "a"})
		for range 3 {
			if b.flushOnce() == nil {
				t.Fatal("flush succeeded without a leader")
			}
		}
		if b.Pending() != 1 || b.DroppedTotal() != 0 {
			t.Fatalf("pending %d, dropped %d", b.Pending(), b.DroppedTotal())
		}
	})
}
