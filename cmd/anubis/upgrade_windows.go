package main

import "io/fs"

func copyOwner(fs.FileInfo, string) error { return nil }
