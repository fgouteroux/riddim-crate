package disk

import "path/filepath"

// Of returns the disk of a full path, such as "E:".
func Of(file string) string { return filepath.VolumeName(file) }
