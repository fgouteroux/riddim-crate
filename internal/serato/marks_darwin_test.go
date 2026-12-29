package serato

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"riddim-crate/internal/fixture"
)

// marks lists the "._" files of a disk.
func marks(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "._") {
			out = append(out, strings.TrimPrefix(file, dir))
		}
		return nil
	})
	return out
}

// macOS puts a "._" file next to what a program writes on exFAT. When the test
// is started from a program without that mark, there is none to remove, but the
// rest is checked all the same.
func TestNoMarksOnExFAT(t *testing.T) {
	root := fixture.ExFAT(t)
	l := Library{Serato: filepath.Join(root, "_Serato_"), Database: filepath.Join(root, "db", "Library"), Backups: filepath.Join(root, "backups")}
	crates := filepath.Join(l.Serato, "Subcrates")
	for i := range 300 {
		fixture.Put(t, filepath.Join(crates, fmt.Sprintf("Crate %d.crate", i)), string(NewCrate()))
	}
	fixture.Put(t, filepath.Join(l.Serato, "database V2"), "old")
	fixture.Put(t, filepath.Join(l.Serato, "Library", "location.sqlite"), "old")
	fixture.Put(t, filepath.Join(l.Database, "master.sqlite"), "old")
	os.Mkdir(l.Backups, 0o755)
	t.Logf("%d marks made by macOS for the test files", len(marks(t, root)))

	dir, err := l.Backup()
	if err != nil {
		t.Fatal(err)
	}
	if m := marks(t, dir); len(m) > 0 {
		t.Errorf("in the backup: %d, %q", len(m), m[:min(3, len(m))])
	}
	os.Rename(dir, filepath.Join(l.Backups, "serato-backup-2020-01-02-030405"))

	s := Step{File: filepath.Join(crates, "New.crate"), Data: NewCrate()}
	if err := s.Write(); err != nil {
		t.Fatal(err)
	}
	for _, m := range marks(t, crates) {
		if m == "/._New.crate" {
			t.Error("the new crate has a mark")
		}
	}
	// what somebody added to a file is not lost
	tagged := filepath.Join(l.Serato, "neworder.pref")
	fixture.Put(t, tagged, "order")
	if err := unix.Setxattr(tagged, "com.example.tag", []byte("mine"), 0); err != nil {
		t.Fatal(err)
	}

	list, err := l.SavedBackups()
	if err != nil || len(list) != 1 {
		t.Fatalf("%+v, %v", list, err)
	}
	// a failure in the middle puts everything back
	before := state(t, l)
	unlock := lock(t, filepath.Join(l.Database, "master.sqlite"))
	_, err = l.Restore(list[0])
	unlock()
	if err == nil || !strings.Contains(err.Error(), "put back") {
		t.Fatalf("restore with a locked file: %v", err)
	}
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Error("the failed restore changed something")
	}

	time.Sleep(time.Second) // the name of a backup has its time, in seconds
	if _, err := l.Restore(list[0]); err != nil {
		t.Fatal(err)
	}
	files, err := crateFiles(crates)
	if err != nil || len(files) != 300 {
		t.Errorf("%d crates, %v", len(files), err)
	}
	var left []string
	for _, m := range marks(t, root) {
		// neworder.pref has the tag, and the test itself made the folder Library
		if strings.HasPrefix(m, "/_Serato_/") && m != "/_Serato_/._neworder.pref" && m != "/_Serato_/._Library" || strings.Contains(m, ".restore-") || strings.HasPrefix(m, "/db/Library/") {
			left = append(left, m)
		}
	}
	if len(left) > 0 {
		t.Errorf("after the restore: %d, %q", len(left), left[:min(5, len(left))])
	}
	value := make([]byte, 10)
	if n, err := unix.Getxattr(tagged, "com.example.tag", value); err != nil || string(value[:n]) != "mine" {
		t.Errorf("the tag is lost: %v", err)
	}
}
