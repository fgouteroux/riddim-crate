package serato

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
)

func fakeLibrary(t *testing.T) Library {
	t.Helper()
	root := t.TempDir()
	l := Library{Serato: filepath.Join(root, "Music", "_Serato_"), Database: filepath.Join(root, "App", "Library"), Backups: filepath.Join(root, "Music")}
	fixture.Put(t, filepath.Join(l.Serato, "Subcrates", "Old.crate"), "old")
	fixture.Put(t, filepath.Join(l.Serato, "database V2"), "db2 old")
	fixture.Put(t, filepath.Join(l.Serato, "Recording", "set.wav"), "my set")
	fixture.Put(t, filepath.Join(l.Database, "master.sqlite"), "master old")
	fixture.Put(t, filepath.Join(l.Database, "Backups", "1.zip"), "zip")
	return l
}

// state returns the content of the library, without the backups.
func state(t *testing.T, l Library) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range []string{l.Serato, l.Database} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			rel, _ := filepath.Rel(filepath.Dir(root), p)
			out[filepath.ToSlash(rel)] = string(data)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

// change alters the library, as an import followed by Serato would.
func change(t *testing.T, l Library) {
	fixture.Put(t, filepath.Join(l.Serato, "Subcrates", "New.crate"), "new")
	fixture.Put(t, filepath.Join(l.Serato, "Subcrates", "Old.crate"), "changed")
	fixture.Put(t, filepath.Join(l.Serato, "database V2"), "db2 new")
	fixture.Put(t, filepath.Join(l.Database, "master.sqlite"), "master new")
	fixture.Put(t, filepath.Join(l.Database, "master.sqlite-wal"), "journal")
}

// oldBackup makes a backup dated in the past, as names go by the second.
func oldBackup(t *testing.T, l Library) Saved {
	t.Helper()
	dir, err := l.Backup()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, filepath.Join(l.Backups, "serato-backup-2020-01-02-030405")); err != nil {
		t.Fatal(err)
	}
	list, err := l.SavedBackups()
	if err != nil || len(list) != 1 {
		t.Fatalf("backups: %+v, %v", list, err)
	}
	return list[0]
}

func TestRestore(t *testing.T) {
	l := fakeLibrary(t)
	before := state(t, l)
	b := oldBackup(t, l)
	if b.Crates != 1 || b.drive == (drive{}) || b.Serato != l.Serato {
		t.Errorf("backup: %+v", b)
	}
	change(t, l)
	after := state(t, l)

	safety, err := l.Restore(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Errorf("restored: %v\nwant: %v", got, before)
	}
	// the restore can itself be undone
	list, err := l.SavedBackups()
	if err != nil || len(list) != 2 || list[0].Dir != safety {
		t.Fatalf("backups: %+v, %v", list, err)
	}
	os.Rename(safety, filepath.Join(l.Backups, "serato-backup-2021-01-02-030405"))
	list, _ = l.SavedBackups()
	if _, err := l.Restore(list[0]); err != nil {
		t.Fatal(err)
	}
	if got := state(t, l); !reflect.DeepEqual(got, after) {
		t.Errorf("undone: %v\nwant: %v", got, after)
	}
}

func TestRestoreFailureChangesNothing(t *testing.T) {
	l := fakeLibrary(t)
	b := oldBackup(t, l)
	change(t, l)
	before := state(t, l)
	// Serato, or another program, keeps the database open
	unlock := lock(t, filepath.Join(l.Database, "master.sqlite"))
	safety, err := l.Restore(b)
	unlock()
	if err == nil || !strings.Contains(err.Error(), "put back") || safety == "" {
		t.Fatalf("restore with a locked file: %q, %v", safety, err)
	}
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Errorf("after the failure: %v\nwant: %v", got, before)
	}
}

// Serato can be opened during the copies: this is seen before the exchange.
func TestSeratoOpenedMeanwhile(t *testing.T) {
	l := fakeLibrary(t)
	b := oldBackup(t, l)
	change(t, l)
	before := state(t, l)
	for allowed := range 2 {
		calls := 0
		l.Closed = func() error {
			if calls++; calls > allowed {
				return errTest
			}
			return nil
		}
		safety, err := l.Restore(b)
		if err == nil || !strings.Contains(err.Error(), "nothing was changed") || (safety != "") != (allowed == 1) {
			t.Errorf("%q, %v", safety, err)
		}
		if got := state(t, l); !reflect.DeepEqual(got, before) {
			t.Errorf("%v\nwant: %v", got, before)
		}
	}
	l.Closed = func() error { return errTest }
	if dir, err := l.Backup(); err == nil || dir != "" {
		t.Errorf("backup with Serato open: %q, %v", dir, err)
	}
}

func TestRestoreChecksDrive(t *testing.T) {
	l := fakeLibrary(t)
	b := oldBackup(t, l)
	other := b
	other.drive.serial++
	if _, err := l.Restore(other); err == nil {
		t.Error("restored to another drive")
	}
	other = b
	other.Serato = filepath.Join(l.Backups, "missing", "_Serato_")
	if _, err := l.Restore(other); err == nil {
		t.Error("restored to a missing folder")
	}
}

func TestSavedBackups(t *testing.T) {
	l := fakeLibrary(t)
	fixture.Put(t, filepath.Join(l.Backups, "Sauvegarde Serato 2026-12-27 105052", "Subcrates", "A.crate"), "")
	fixture.Put(t, filepath.Join(l.Backups, "Sauvegarde Serato 2026-12-27 105052", "Library", "master.sqlite"), "x")
	fixture.Put(t, filepath.Join(l.Backups, "serato-backup-2026-12-27-120000", "Subcrates", "A.crate"), "") // interrupted
	fixture.Put(t, filepath.Join(l.Backups, "serato-backup-mine", "Library", "master.sqlite"), "x")
	list, err := l.SavedBackups()
	if !noManifest {
		if err != nil || len(list) != 0 {
			t.Errorf("%+v, %v", list, err)
		}
		return
	}
	if err != nil || len(list) != 1 || list[0].Crates != 1 || list[0].Time.Hour() != 10 || list[0].Serato != l.Serato {
		t.Errorf("%+v, %v", list, err)
	}
}

var errTest = os.ErrPermission

func TestOtherBackupFolder(t *testing.T) {
	l := fakeLibrary(t)
	l.Music = l.Backups
	former := oldBackup(t, l)
	l.Backups = filepath.Join(t.TempDir(), "Drive")
	// the drive is not connected
	if dir, err := l.Backup(); err == nil || dir != "" {
		t.Errorf("backup without the drive: %q, %v", dir, err)
	}
	if list, err := l.SavedBackups(); err != nil || len(list) != 1 || list[0].Dir != former.Dir {
		t.Errorf("without the drive: %+v, %v", list, err)
	}
	if err := os.Mkdir(l.Backups, 0o755); err != nil {
		t.Fatal(err)
	}
	dir, err := l.Backup()
	if err != nil || filepath.Dir(dir) != l.Backups {
		t.Fatalf("%q, %v", dir, err)
	}
	if list, err := l.SavedBackups(); err != nil || len(list) != 2 || list[0].Dir != dir || list[1].Dir != former.Dir {
		t.Errorf("both folders: %+v, %v", list, err)
	}
}

// A drive can come from a Mac: its "._" files are not crates, on Windows either.
func TestMacFilesAreNotCrates(t *testing.T) {
	for name, want := range map[string]bool{"A.crate": true, "._A.crate": false, "A.txt": false, "_A.crate": true} {
		if _, ok := crateOf(name); ok != want {
			t.Errorf("%s: %v", name, ok)
		}
	}
}
