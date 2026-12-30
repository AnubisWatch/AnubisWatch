// Package diskspace tells how much room a disk has.
package diskspace

// Of is not implemented on Windows.
func Of(string) (free, total int64, ok bool) { return 0, 0, false }
