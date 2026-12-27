package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func fakeLibrary(t *testing.T) library {
	t.Helper()
	root := t.TempDir()
	l := library{serato: filepath.Join(root, "Music", "_Serato_"), database: filepath.Join(root, "App", "Library"), backups: filepath.Join(root, "Music")}
	put(t, filepath.Join(l.serato, "Subcrates", "Old.crate"), "old")
	put(t, filepath.Join(l.serato, "database V2"), "db2 old")
	put(t, filepath.Join(l.serato, "Recording", "set.wav"), "my set")
	put(t, filepath.Join(l.database, "master.sqlite"), "master old")
	put(t, filepath.Join(l.database, "Backups", "1.zip"), "zip")
	return l
}

func put(t *testing.T, file, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// state returns the content of the library, without the backups.
func state(t *testing.T, l library) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, root := range []string{l.serato, l.database} {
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
func change(t *testing.T, l library) {
	put(t, filepath.Join(l.serato, "Subcrates", "New.crate"), "new")
	put(t, filepath.Join(l.serato, "Subcrates", "Old.crate"), "changed")
	put(t, filepath.Join(l.serato, "database V2"), "db2 new")
	put(t, filepath.Join(l.database, "master.sqlite"), "master new")
	put(t, filepath.Join(l.database, "master.sqlite-wal"), "journal")
}

// oldBackup makes a backup dated in the past, as names go by the second.
func oldBackup(t *testing.T, l library) saved {
	t.Helper()
	dir, err := l.backup()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, filepath.Join(l.backups, "serato-backup-2020-01-02-030405")); err != nil {
		t.Fatal(err)
	}
	list, err := l.savedBackups()
	if err != nil || len(list) != 1 {
		t.Fatalf("backups: %+v, %v", list, err)
	}
	return list[0]
}

func TestRestore(t *testing.T) {
	l := fakeLibrary(t)
	before := state(t, l)
	b := oldBackup(t, l)
	if b.Crates != 1 || b.serial == 0 || b.Serato != l.serato {
		t.Errorf("backup: %+v", b)
	}
	change(t, l)
	after := state(t, l)

	safety, err := l.restore(b)
	if err != nil {
		t.Fatal(err)
	}
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Errorf("restored: %v\nwant: %v", got, before)
	}
	// the restore can itself be undone
	list, err := l.savedBackups()
	if err != nil || len(list) != 2 || list[0].dir != safety {
		t.Fatalf("backups: %+v, %v", list, err)
	}
	os.Rename(safety, filepath.Join(l.backups, "serato-backup-2021-01-02-030405"))
	list, _ = l.savedBackups()
	if _, err := l.restore(list[0]); err != nil {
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
	f, err := os.Open(filepath.Join(l.database, "master.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	safety, err := l.restore(b)
	f.Close()
	if err == nil || !strings.Contains(err.Error(), "put back") || safety == "" {
		t.Fatalf("restore with a locked file: %q, %v", safety, err)
	}
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Errorf("after the failure: %v\nwant: %v", got, before)
	}
}

func TestRestoreChecksDrive(t *testing.T) {
	l := fakeLibrary(t)
	b := oldBackup(t, l)
	other := b
	other.serial++
	if _, err := l.restore(other); err == nil {
		t.Error("restored to another drive")
	}
	other = b
	other.Serato = filepath.Join(l.backups, "missing", "_Serato_")
	if _, err := l.restore(other); err == nil {
		t.Error("restored to a missing folder")
	}
}

func TestSavedBackups(t *testing.T) {
	l := fakeLibrary(t)
	put(t, filepath.Join(l.backups, "Sauvegarde Serato 2026-12-27 105052", "Subcrates", "A.crate"), "")
	put(t, filepath.Join(l.backups, "Sauvegarde Serato 2026-12-27 105052", "Library", "master.sqlite"), "x")
	put(t, filepath.Join(l.backups, "serato-backup-2026-12-27-120000", "Subcrates", "A.crate"), "") // interrupted
	put(t, filepath.Join(l.backups, "serato-backup-mine", "Library", "master.sqlite"), "x")
	list, err := l.savedBackups()
	if err != nil || len(list) != 1 || list[0].Crates != 1 || list[0].Time.Hour() != 10 || list[0].Serato != l.serato {
		t.Errorf("%+v, %v", list, err)
	}
}

func TestGUIRestore(t *testing.T) {
	g, srv := startGUI(t, "")
	l := fakeLibrary(t)
	open := true
	g.library = func() (library, error) { return l, nil }
	g.checkClosed = func() error {
		if open {
			return errTest
		}
		return nil
	}
	before := state(t, l)
	b := oldBackup(t, l)
	change(t, l)

	var list struct{ Backups []saved }
	if code := post(t, srv, "/api/backups?token=secret", request{}, &list); code != 200 || len(list.Backups) != 1 || list.Backups[0].Time.Before(time.Unix(0, 0)) {
		t.Fatalf("list: %d %+v", code, list)
	}
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Name}, nil); code != 400 {
		t.Errorf("restored while Serato is open: %d", code)
	}
	open = false
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: `..\` + b.Name}, nil); code != 400 {
		t.Errorf("unknown name accepted: %d", code)
	}
	g.initial.out = "test"
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Name}, nil); code != 400 {
		t.Errorf("restored in test mode: %d", code)
	}
	g.initial.out = ""
	if code := post(t, srv, "/api/restore?token=secret", request{Backup: b.Name}, nil); code != 200 {
		t.Fatalf("restore: %d", code)
	}
	if got := state(t, l); !reflect.DeepEqual(got, before) {
		t.Errorf("restored: %v", got)
	}
}

var errTest = os.ErrPermission
