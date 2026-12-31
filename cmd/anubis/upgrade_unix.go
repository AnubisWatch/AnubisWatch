//go:build !windows

package main

import (
	"io/fs"
	"os"
	"syscall"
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
