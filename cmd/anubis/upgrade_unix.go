//go:build !windows

package main

import (
	"io/fs"
	"math"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// copyOwner gives path the owner recorded in info. Only root can do that, and
// only root needs to.
func copyOwner(info fs.FileInfo, path string) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || os.Geteuid() != 0 {
		return nil
	}
	return os.Lchown(path, int(stat.Uid), int(stat.Gid))
}

func freeBytes(dir string) (int64, bool) {
	var stat unix.Statfs_t
	if err := unix.Statfs(dir, &stat); err != nil {
		return 0, false
	}
	free := float64(stat.Bavail) * float64(stat.Bsize)
	if free >= math.MaxInt64 {
		return math.MaxInt64, true
	}
	return int64(free), true
}
