package job

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

func TestBackupFolder(t *testing.T) {
	root := t.TempDir()
	l := serato.Library{Serato: filepath.Join(root, "Music", "_Serato_"), Database: filepath.Join(root, "Library"), Backups: filepath.Join(root, "Music"), Music: filepath.Join(root, "Music")}
	chosen, settings := filepath.Join(root, "Drive"), filepath.Join(root, "settings.json")
	for _, bad := range []string{"", "{", `{"backups": 3}`, `{"backups": "relative"}`, `{"lang": "fr"}`} {
		fixture.Put(t, settings, bad)
		if got := WithBackups(l, settings); !reflect.DeepEqual(got, l) {
			t.Errorf("%s: %+v", bad, got)
		}
	}
	data, _ := json.Marshal(map[string]string{"backups": chosen})
	fixture.Put(t, settings, string(data))
	if got := WithBackups(l, settings); got.Backups != chosen || got.Music != l.Music {
		t.Errorf("%+v", got)
	}

	for _, dir := range []string{chosen, l.Serato, filepath.Join(l.Serato, "Subcrates"), l.Database, l.Serato + "-other"} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for dir, good := range map[string]bool{chosen: true, l.Music: true, l.Serato + "-other": true, l.Serato: false,
		filepath.Join(l.Serato, "Subcrates"): false, l.Database: false, filepath.Join(root, "none"): false} {
		if err := CheckBackupFolder(l, dir); (err == nil) != good {
			t.Errorf("%s: %v", dir, err)
		}
	}
	if left, _ := os.ReadDir(chosen); len(left) != 0 {
		t.Errorf("left in the folder: %v", left)
	}
}

// An import must follow the choice made in the window.
func TestImportBackupFolder(t *testing.T) {
	t.Setenv("AppData", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	chosen := t.TempDir()
	data, _ := json.Marshal(map[string]string{"backups": chosen})
	fixture.Put(t, SettingsFile(""), string(data))
	j, err := Destination(disk.Of(os.Getenv("LOCALAPPDATA")), "") // "/" on a Mac
	if err != nil || j.lib.Backups != chosen {
		t.Errorf("%+v, %v", j.lib, err)
	}
}
