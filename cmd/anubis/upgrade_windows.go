package main

import "io/fs"

func copyOwner(fs.FileInfo, string) error { return nil }

func freeBytes(string) (int64, bool) { return 0, false }
