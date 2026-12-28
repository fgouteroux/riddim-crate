package disk

import (
	"os"
	"syscall"
)

// Of returns the disk of a full path: "/Volumes/NAME", or "/" for the disk of
// the system. Links are not followed.
func Of(file string) string { return macDisk(file, isMounted) }

// isMounted tells a disk from a plain folder of /Volumes, and from the link to
// the disk of the system that is also there.
func isMounted(dir string) bool {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return false
	}
	above, err := os.Lstat(volumes)
	if err != nil {
		return false
	}
	a, okA := info.Sys().(*syscall.Stat_t)
	b, okB := above.Sys().(*syscall.Stat_t)
	return okA && okB && a.Dev != b.Dev
}
