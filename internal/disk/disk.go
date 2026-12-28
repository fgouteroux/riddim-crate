// Package disk splits the path of a file into its disk and the path that Serato
// writes in its crates, and puts them together again.
package disk

import (
	"path/filepath"
	"strings"
)

// Track returns the path of a file as Serato writes it: from the root of its
// disk, with /, and without a / at the start. disk comes from Of.
func Track(disk, file string) string {
	if file == disk { // "/Volumes/NAME" is a folder, "E:" is not
		return ""
	}
	return Composed(filepath.ToSlash(strings.TrimPrefix(file, root(disk))))
}

// File is the opposite of Track. On a Mac, the accents of the result may not be
// written as in the name on the disk: both open the same file.
func File(disk, track string) string { return root(disk) + filepath.FromSlash(track) }

// Same reports whether two full paths are on the same disk.
func Same(a, b string) bool { return strings.EqualFold(Composed(Of(a)), Composed(Of(b))) }

func root(disk string) string {
	const separator = string(filepath.Separator)
	return strings.TrimSuffix(disk, separator) + separator
}
