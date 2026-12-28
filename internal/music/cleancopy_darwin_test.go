package music

import (
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
)

// The copy goes to a drive that is often read on Windows too.
func TestCopyWithoutMarks(t *testing.T) {
	root := fixture.ExFAT(t)
	from := filepath.Join(t.TempDir(), "a.mp3")
	fixture.WriteTrack(t, from, "Title", "90", "Am")
	for _, to := range []string{"New/Folder/a.mp3", "New/Folder/b.mp3"} {
		if err := copyChecked(t.Context(), from, filepath.Join(root, to), &Progress{}); err != nil {
			t.Fatal(err)
		}
	}
	if err := (RekordboxFile{}).Save(filepath.Join(root, "New", "list.xml")); err != nil {
		t.Fatal(err)
	}
	files := 0
	filepath.WalkDir(filepath.Join(root), func(file string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasPrefix(d.Name(), "._") {
			t.Errorf("%s is left", file)
		} else if err == nil && !d.IsDir() && strings.Contains(file, "New") {
			files++
		}
		return nil
	})
	if files != 3 {
		t.Errorf("%d files", files)
	}
}
