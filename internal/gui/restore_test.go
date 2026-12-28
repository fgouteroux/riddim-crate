package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/job"
	"riddim-crate/internal/serato"
)

func fakeLibrary(t *testing.T) serato.Library {
	t.Helper()
	root := t.TempDir()
	l := serato.Library{Serato: filepath.Join(root, "Music", "_Serato_"), Database: filepath.Join(root, "App", "Library"), Backups: filepath.Join(root, "Music")}
	fixture.Put(t, filepath.Join(l.Serato, "Subcrates", "Old.crate"), "old")
	fixture.Put(t, filepath.Join(l.Serato, "database V2"), "db2 old")
	fixture.Put(t, filepath.Join(l.Serato, "Recording", "set.wav"), "my set")
	fixture.Put(t, filepath.Join(l.Database, "master.sqlite"), "master old")
	fixture.Put(t, filepath.Join(l.Database, "Backups", "1.zip"), "zip")
	return l
}

// state returns the content of the library, without the backups.
func state(t *testing.T, l serato.Library) map[string]string {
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
func change(t *testing.T, l serato.Library) {
	fixture.Put(t, filepath.Join(l.Serato, "Subcrates", "New.crate"), "new")
	fixture.Put(t, filepath.Join(l.Serato, "Subcrates", "Old.crate"), "changed")
	fixture.Put(t, filepath.Join(l.Serato, "database V2"), "db2 new")
	fixture.Put(t, filepath.Join(l.Database, "master.sqlite"), "master new")
	fixture.Put(t, filepath.Join(l.Database, "master.sqlite-wal"), "journal")
}

// oldBackup makes a backup dated in the past, as names go by the second.
func oldBackup(t *testing.T, l serato.Library) serato.Saved {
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

func TestGUIRestore(t *testing.T) {
	g, srv := startGUI(t, "")
	l := fakeLibrary(t)
	open := true
	g.library = func() (serato.Library, error) { return l, nil }
	g.checkClosed = func() error {
		if open {
			return os.ErrPermission
		}
		return nil
	}
	before := state(t, l)
	b := oldBackup(t, l)
	change(t, l)

	var list struct{ Backups []serato.Saved }
	if code := post(t, srv, "/api/backups?token=secret", request{}, &list); code != 200 || len(list.Backups) != 1 || list.Backups[0].Time.Before(time.Unix(0, 0)) {
		t.Fatalf("list: %d %+v", code, list)
	}
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Name}, nil); code != 400 {
		t.Errorf("restored while Serato is open: %d", code)
	}
	var got struct {
		Crates   []serato.SavedCrate
		Compared bool
	}
	if code := post(t, srv, "/api/backup-crates?token=secret", request{Backup: b.Name}, &got); code != 200 || !got.Compared || len(got.Crates) != 2 {
		t.Errorf("contents while Serato is open: %d %+v", code, got)
	}
	for _, name := range []string{`..\` + b.Name, ""} {
		if code := post(t, srv, "/api/backup-crates?token=secret", request{Backup: name}, nil); code != 400 {
			t.Errorf("contents of %q: %d", name, code)
		}
	}
	if code := post(t, srv, "/api/backup-tracks?token=secret", request{Backup: b.Name, Crate: "None"}, nil); code != 400 {
		t.Errorf("tracks of an unknown crate: %d", code)
	}
	if code := post(t, srv, "/api/backup-now?token=secret", request{}, nil); code != 400 {
		t.Errorf("backed up while Serato is open: %d", code)
	}
	open = false
	var made struct{ Backup string }
	if code := post(t, srv, "/api/backup-now?token=secret", request{}, &made); code != 200 {
		t.Fatalf("backup: %d", code)
	}
	if data, err := os.ReadFile(filepath.Join(made.Backup, "Library", "master.sqlite")); err != nil || string(data) != "master new" {
		t.Errorf("backup made: %q, %v", data, err)
	}
	if err := os.Rename(made.Backup, filepath.Join(l.Backups, "serato-backup-2020-01-03-030405")); err != nil {
		t.Fatal(err) // the next one can be made in the same second
	}
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: `..\` + b.Name}, nil); code != 400 {
		t.Errorf("unknown name accepted: %d", code)
	}
	g.initial.Out = "test"
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Name}, nil); code != 400 {
		t.Errorf("restored in test mode: %d", code)
	}
	g.initial.Out = ""
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Name}, nil); code != 200 {
		t.Fatalf("restore: %d", code)
	}
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Errorf("restored: %v", got)
	}
}

func TestRemoveBackup(t *testing.T) {
	g, srv := startGUI(t, "")
	l, bin := fakeLibrary(t), t.TempDir()
	g.library = func() (serato.Library, error) { return l, nil }
	g.log = &job.Journal{File: filepath.Join(t.TempDir(), job.JournalName)}
	b := oldBackup(t, l)
	before := state(t, l)
	send := func(name string) int {
		return post(t, srv, "/api/remove-backup?token=secret", request{Backup: name}, nil)
	}
	g.recycle = nil
	if send(b.Name) == 200 {
		t.Error("removed in test mode")
	}
	var gone []string
	g.recycle = func(file string) error {
		gone = append(gone, file)
		return os.Rename(file, filepath.Join(bin, "1"))
	}
	g.binRoom = func(string) (int64, error) { return 3, nil }
	if send(b.Name) == 200 {
		t.Error("removed with a full Recycle Bin")
	}
	g.binRoom = func(string) (int64, error) { return 1 << 30, nil }
	// only a backup can be removed
	for _, name := range []string{"", ".", "_Serato_", filepath.Join("_Serato_", "Subcrates")} {
		if send(name) == 200 {
			t.Errorf("%q removed", name)
		}
	}
	if len(gone) > 0 {
		t.Fatalf("removed: %v", gone)
	}
	if code := send(b.Name); code != 200 || !reflect.DeepEqual(gone, []string{b.Dir}) {
		t.Errorf("%d %v", code, gone)
	}
	if list, err := l.SavedBackups(); err != nil || len(list) != 0 {
		t.Errorf("left: %v %v", list, err)
	}
	if !reflect.DeepEqual(state(t, l), before) {
		t.Error("the library was changed")
	}
	checkLog(t, g.log, "START remove a backup | backup: "+b.Dir, "REMOVED to the Recycle Bin | file: "+b.Dir, "DONE")
}
