package disk

import (
	"os"
	"path/filepath"
)

// Of returns the disk of a full path, such as "E:".
func Of(file string) string { return filepath.VolumeName(file) }

// Extra is for Macs.
func Extra(string) bool { return false }

// DropMark is for Macs.
func DropMark(string) {}

// DropMarks is for Macs.
func DropMarks(string) {}

// MakeFolder makes a folder, with those that it is in.
func MakeFolder(dir string) error { return os.MkdirAll(dir, 0o755) }

// CannotOpen is for Macs.
func CannotOpen(error) bool { return false }

// Composed returns a name as it is: on Windows, the same accent encoded in two
// ways makes two files.
func Composed(name string) string { return name }
