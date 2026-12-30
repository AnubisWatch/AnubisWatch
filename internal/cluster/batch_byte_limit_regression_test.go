package cluster

import (
	"github.com/AnubisWatch/anubiswatch/internal/core"
	"testing"
	"time"
)

func TestBatchByteLimit(t *testing.T) {
	run := func(limit int) int {
		a := &fakeApplier{}
		b := NewBatcher(a.apply, time.Hour, newTestLogger())
		b.maxBytes = limit
		for _, k := range []string{"a", "b"} {
			b.Enqueue(core.FSMCommand{Op: core.FSMSet, Key: k, Value: []byte("123")})
		}
		if err := b.flushOnce(); err != nil {
			t.Fatal(err)
		}
		n := b.Pending()
		if err := b.flushOnce(); err != nil {
			t.Fatal(err)
		}
		if keys := a.keys(); len(keys) != 2 || keys[0] != "a" || keys[1] != "b" {
			t.Fatal(keys)
		}
		return n
	}
	for _, tc := range []struct {
		input int
		want  int
	}{{8, 0}, {7, 1}, {4, 1}, {3, 1}, {9, 0}} {
		got := run(tc.input)
		if got != tc.want {
			t.Fatalf("input %v got %v want %v", tc.input, got, tc.want)
		}
	}
}
