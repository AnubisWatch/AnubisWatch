package core

import (
	"errors"
	"fmt"
	"syscall"
	"testing"
)

func TestDiskLow(t *testing.T) {
	const mb, gb = uint64(1) << 20, uint64(1) << 30
	for _, tc := range []struct {
		free, total uint64
		low, clear  bool
	}{
		{0, 0, false, false}, // not reported
		{0, 40 * gb, true, false},
		{gb - 1, 40 * gb, true, false},
		{gb, 40 * gb, false, false},
		{2 * gb, 40 * gb, false, true},
		{99 * mb, 1000 * mb, true, false}, // a small disk: a tenth
		{200 * mb, 1000 * mb, false, true},
	} {
		r := NodeReport{DiskFreeBytes: tc.free, DiskTotalBytes: tc.total}
		if r.DiskLow() != tc.low || r.DiskClear() != tc.clear {
			t.Errorf("%d of %d: low %t clear %t", tc.free, tc.total, r.DiskLow(), r.DiskClear())
		}
	}
}

func TestIsDiskFull(t *testing.T) {
	for _, err := range []error{
		fmt.Errorf("WAL append failed: %w", syscall.ENOSPC),
		errors.New("storage write failed: database or disk is full (13)"),
		errors.New("leader: write /data/wal.log: no space left on device"),
	} {
		if !IsDiskFull(err) {
			t.Errorf("not recognized: %v", err)
		}
	}
	if IsDiskFull(nil) || IsDiskFull(errors.New("timeout")) {
		t.Error("another error counts as a full disk")
	}
}
