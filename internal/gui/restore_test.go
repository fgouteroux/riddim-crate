package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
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
	open = false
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
