package serato

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"riddim-crate/internal/fixture"
)

// A backup holds the crates of every drive, and a restore puts them all back.
func TestBackupOfOtherDrives(t *testing.T) {
	l := fakeLibrary(t)
	first := filepath.Join(t.TempDir(), "_Serato_")
	second := filepath.Join(t.TempDir(), "_Serato_") // same letter in this test
	l.Folders = func() []string { return []string{l.Serato, first, second} }
	put := func(folder, name string, tracks ...string) {
		fixture.Put(t, filepath.Join(folder, "Subcrates", name+".crate"), string(AppendTracks(NewCrate(), tracks)))
	}
	put(l.Serato, "Old", "pc.mp3")
	put(l.Serato, "Both", "pc.mp3")
	put(first, "Both", "a.mp3", "b.mp3")
	put(first, "Drive only", "a.mp3")
	put(first, "Moved", "a.mp3")
	put(second, "Both", "c.mp3")
	fixture.Put(t, filepath.Join(first, "Library", "location.sqlite"), "drive old")
	fixture.Put(t, filepath.Join(first, "Library", "Backups", "1.zip"), "zip")
	all := func() []map[string]string {
		var out []map[string]string
		for _, folder := range []string{l.Serato, first, second} {
			out = append(out, state(t, Library{Serato: folder, Database: l.Database}))
		}
		return out
	}

	before := all()
	b := oldBackup(t, l)
	if b.Crates != 4 || len(b.others) != 2 || b.others[0].dir == b.others[1].dir {
		t.Fatalf("backup: %+v", b)
	}
	change(t, l)
	put(l.Serato, "Old", "pc.mp3")
	put(l.Serato, "Moved", "pc.mp3")
	put(first, "Both", "b.mp3")
	put(first, "New", "z.mp3")
	os.Remove(filepath.Join(first, "Subcrates", "Moved.crate"))
	fixture.Put(t, filepath.Join(first, "Library", "location.sqlite"), "drive new")
	fixture.Put(t, filepath.Join(first, "Library", "location.sqlite-wal"), "journal")
	os.Remove(filepath.Join(l.Serato, "Subcrates", "New.crate")) // unreadable
	after := all()

	got, compared, err := b.Contents()
	want := []SavedCrate{{"Both", 4, Changed, 1, 0}, {"Drive only", 1, Same, 0, 0}, {"Moved", 1, Changed, 1, 1}, {"New", 1, Added, 0, 0}, {"Old", 1, Same, 0, 0}}
	if err != nil || !compared || !reflect.DeepEqual(got, want) {
		t.Errorf("contents: %+v, %v, %v", got, compared, err)
	}
	tracks, err := b.Tracks("both")
	if err != nil || !reflect.DeepEqual(tracks, []SavedTrack{{"pc.mp3", Same}, {"a.mp3", Gone}, {"b.mp3", Same}, {"c.mp3", Same}}) {
		t.Errorf("tracks: %+v, %v", tracks, err)
	}

	// another drive has the letter of one of them: nothing is touched
	wrong := b
	wrong.others = append([]part{}, b.others...)
	wrong.others[1].drive.serial++
	if _, err := l.Restore(wrong); err == nil {
		t.Error("restored to another drive")
	}
	if _, compared, err := wrong.Contents(); err != nil || compared {
		t.Errorf("compared with another drive: %v, %v", compared, err)
	}
	if !reflect.DeepEqual(all(), after) {
		t.Fatal("the library was changed")
	}

	// the program does not see the drives by itself: the backup names them
	seen := l.Folders
	l.Folders = nil
	safety, err := l.Restore(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := all(); !reflect.DeepEqual(got, before) {
		t.Errorf("restored: %v\nwant: %v", got, before)
	}
	l.Folders = seen
	list, err := l.SavedBackups()
	if err != nil || len(list) != 2 || list[0].Dir != safety || len(list[0].others) != 2 {
		t.Fatalf("backups: %+v, %v", list, err)
	}
	os.Rename(safety, filepath.Join(l.Backups, "serato-backup-2021-01-02-030405"))
	list, _ = l.SavedBackups()
	if _, err := l.Restore(list[0]); err != nil {
		t.Fatal(err)
	}
	if got := all(); !reflect.DeepEqual(got, after) {
		t.Errorf("undone: %v\nwant: %v", got, after)
	}
}

// What Windows and a Mac write in a manifest cannot be restored on the other.
func TestManifestOfOtherSystem(t *testing.T) {
	l := fakeLibrary(t)
	b := oldBackup(t, l)
	if l.Elsewhere() {
		t.Error("this backup comes from here")
	}
	here, there := `{"serato": "D:\\_Serato_", "volume": 7}`, `{"serato": "/Volumes/A/_Serato_", "volume": 0, "uuid": "X"}`
	want := drive{serial: 7}
	if filepath.Separator == '/' {
		here, there, want = there, here, drive{uuid: "X"}
	}
	fixture.Put(t, filepath.Join(b.Dir, manifestName), there)
	if list, err := l.SavedBackups(); err != nil || len(list) != 0 || !l.Elsewhere() {
		t.Errorf("%+v, %v", list, err)
	}
	fixture.Put(t, filepath.Join(b.Dir, manifestName), here)
	if list, err := l.SavedBackups(); err != nil || len(list) != 1 || list[0].drive != want || l.Elsewhere() {
		t.Errorf("%+v, %v", list, err)
	}
}

// The folders of a manifest are written to: only plausible ones are accepted.
func TestStrangeManifest(t *testing.T) {
	l := fakeLibrary(t)
	b := oldBackup(t, l)
	for _, others := range []string{
		`{"serato": "C:\\Windows", "folder": "Drive C"}`,
		`{"serato": "D:\\_Serato_", "folder": "..\\Drive D"}`,
		`{"serato": "D:\\_Serato_", "folder": "a\\b"}`,
		`{"serato": "D:\\_Serato_", "folder": ""}`,
	} {
		fixture.Put(t, filepath.Join(b.Dir, manifestName), `{"serato": "D:\\_Serato_", "others": [`+others+`]}`)
		if list, err := l.SavedBackups(); err != nil || len(list) != 0 {
			t.Errorf("%s: %+v, %v", others, list, err)
		}
	}
}
