package disk

import (
	"path"
	"strings"
)

const volumes = "/Volumes"

// macDisk finds the disk of a full path of a Mac. It has no system call of its
// own, so that it can be tested anywhere.
func macDisk(file string, mounted func(dir string) bool) string {
	rest, ok := strings.CutPrefix(path.Clean(file), volumes+"/")
	if !ok {
		return "/"
	}
	name, _, _ := strings.Cut(rest, "/")
	if dir := volumes + "/" + name; mounted(dir) {
		return dir
	}
	return "/"
}
