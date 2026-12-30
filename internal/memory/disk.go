package memory

import (
	"sync/atomic"

	"github.com/AnubisWatch/anubiswatch/internal/core"
	"github.com/AnubisWatch/anubiswatch/internal/diskspace"
)

type diskReading struct{ free, total uint64 }

var disk atomic.Pointer[diskReading]

// ReadDisk notes the free space of the disk that holds dir. Usage reports the
// last reading: it is asked in the middle of the cluster protocol, where a disk
// that does not answer must not hold it up.
func ReadDisk(dir string) {
	free, total, ok := diskspace.Of(dir)
	if !ok {
		return
	}
	disk.Store(&diskReading{uint64(max(free, 0)), uint64(max(total, 0))})
}

func addDisk(report core.NodeReport) core.NodeReport {
	if d := disk.Load(); d != nil {
		report.DiskFreeBytes, report.DiskTotalBytes = d.free, d.total
	}
	return report
}
