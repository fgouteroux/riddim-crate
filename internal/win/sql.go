package win

import (
	"net/url"
	"path/filepath"
	"strings"
)

// How to open an SQLite file: the numbers are those of SQLite.
const (
	SQLReadOnly  = 1
	SQLReadWrite = 2        // only for a copy
	SQLFrozen    = 1 | 0x40 // reads a file that nobody changes, without any file next to it
	SQLCreate    = 2 | 4    // read, write and create: only for tests
)

// frozen is the address of a file that SQLite must take as one that never changes.
func frozen(file string) string {
	file = filepath.ToSlash(file)
	if !strings.HasPrefix(file, "/") { // E:/
		file = "/" + file
	}
	return (&url.URL{Scheme: "file", Path: file, RawQuery: "immutable=1"}).String()
}
