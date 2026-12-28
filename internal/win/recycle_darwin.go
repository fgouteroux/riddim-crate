package win

import (
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"strings"
)

// The Trash of macOS, without the Finder, which would need a permission. macOS
// gives an error if the disk has no Trash: it never deletes the file instead.
const trashScript = `
ObjC.import('Foundation');
function run(argv) {
  const place = $(), error = $();
  const file = $.NSURL.fileURLWithPath($(argv[0]));
  if ($.NSFileManager.defaultManager.trashItemAtURLResultingItemURLError(file, place, error)) return 'moved ' + place.path.js;
  return 'error ' + error.localizedDescription.js;
}`

// Recycle moves a file to the Trash. It refuses when the disk has none.
func Recycle(file string) error {
	_, err := trash(file)
	return err
}

// trash also returns where the file is in the Trash.
func trash(file string) (string, error) {
	if _, err := os.Lstat(file); err != nil {
		return "", err
	}
	out, err := exec.Command("/usr/bin/osascript", "-l", "JavaScript", "-e", trashScript, file).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("macOS could not move it to the Trash: %s", firstLine(out, err))
	}
	answer := strings.TrimSuffix(string(out), "\n")
	place, ok := strings.CutPrefix(answer, "moved ")
	if !ok {
		return "", errors.New(strings.TrimPrefix(answer, "error "))
	}
	if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("the file is still there")
	}
	return place, nil
}

// BinRoom returns how much the Trash can still take: it has no limit on a Mac,
// and macOS does not delete its oldest files. A disk without a Trash is only
// known when a file is moved.
func BinRoom(string) (int64, error) { return math.MaxInt64, nil }

// firstLine is the message of a command that failed.
func firstLine(out []byte, err error) string {
	if line, _, _ := strings.Cut(strings.TrimSpace(string(out)), "\n"); line != "" {
		return line
	}
	return err.Error()
}
