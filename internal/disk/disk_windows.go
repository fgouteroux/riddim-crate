package disk

import "path/filepath"

// Of returns the disk of a full path, such as "E:".
func Of(file string) string { return filepath.VolumeName(file) }

// Composed returns a name as it is: on Windows, the same accent encoded in two
// ways makes two files.
func Composed(name string) string { return name }
