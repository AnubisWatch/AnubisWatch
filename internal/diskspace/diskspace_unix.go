//go:build !windows

// Package diskspace tells how much room a disk has.
package diskspace

import (
	"math"

	"golang.org/x/sys/unix"
)

// Of returns the bytes this process may still write to the disk that holds
// path, and the size of that disk. ok is false when it cannot tell.
func Of(path string) (free, total int64, ok bool) {
	var stat unix.Statfs_t
	if err := unix.Statfs(path, &stat); err != nil || stat.Blocks == 0 {
		return 0, 0, false
	}
	size := float64(stat.Bsize)
	return bytes(float64(stat.Bavail) * size), bytes(float64(stat.Blocks) * size), true
}

func bytes(n float64) int64 {
	if n >= math.MaxInt64 {
		return math.MaxInt64
	}
	return int64(max(n, 0)) // FreeBSD counts below zero when only root has room
}
