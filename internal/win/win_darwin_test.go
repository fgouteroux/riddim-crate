package win

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
	"riddim-crate/internal/disk"
)

func TestTrash(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "RiddimCrate test – Été, l'amour & \"co\" $HOME.mp3")
	if err := os.WriteFile(file, []byte("test"), 0o644); err != nil {
		t.Fatal(err)
	}
	place, err := trash(file)
	if err != nil {
		t.Fatal(err)
	}
	// only what this test put there is taken out of the Trash
	if !strings.Contains(place, "/.Trash") || !strings.HasPrefix(filepath.Base(place), "RiddimCrate test") {
		t.Fatalf("moved to %q", place)
	}
	defer os.Remove(place)
	if got, err := os.ReadFile(place); err != nil || string(got) != "test" {
		t.Errorf("in the Trash: %q, %v", got, err)
	}

	if err := Recycle(filepath.Join(dir, "missing.mp3")); err == nil {
		t.Error("a missing file was accepted")
	}
	locked := filepath.Join(dir, "locked")
	os.Mkdir(locked, 0o755)
	kept := filepath.Join(locked, "kept.mp3")
	os.WriteFile(kept, nil, 0o644)
	os.Chmod(locked, 0o555)
	defer os.Chmod(locked, 0o755)
	if err := Recycle(kept); err == nil {
		t.Error("moved out of a locked folder")
	}
	if _, err := os.Stat(kept); err != nil {
		t.Error("the file is gone:", err)
	}
}

func TestSQL(t *testing.T) {
	file := filepath.Join(t.TempDir(), "It's a \"test\" é.sqlite")
	run := func(mode uintptr, query string) [][]string {
		t.Helper()
		rows, err := QuerySQL(file, mode, query)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	if _, err := QuerySQL(file, SQLReadOnly, `SELECT 1`); err == nil {
		t.Error("a missing file was opened")
	}
	run(SQLCreate, `CREATE TABLE t (id INTEGER, text TEXT, bpm REAL)`)
	run(SQLCreate, `INSERT INTO t VALUES (1, 'a|b,"c"' || char(9) || char(10) || char(31) || '\é強❌', 121.92), (NULL, '', 90.0), (3, NULL, 0.1)`)
	want := [][]string{{"1", "a|b,\"c\"\t\n\x1f\\é強❌", "121.92", "1"}, {"", "", "90.0", ""}, {"3", "", "0.1", "3"}}
	if got := run(SQLReadOnly, `SELECT id, text, bpm, id FROM t`); !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := run(SQLReadOnly, `SELECT id FROM t WHERE id = 9`); got == nil || len(got) != 0 {
		t.Errorf("no line: %q", got)
	}
	for _, query := range []string{`DELETE FROM t`, `SELECT x FROM t`, `SELEC`} {
		if _, err := QuerySQL(file, SQLReadOnly, query); err == nil || !strings.HasPrefix(err.Error(), "SQLite: ") {
			t.Errorf("%s: %v", query, err)
		}
	}
	if got := run(SQLReadOnly, `SELECT count(*) FROM t`); got[0][0] != "3" {
		t.Errorf("changed: %v", got)
	}
}

func TestDiskSum(t *testing.T) {
	for _, size := range []int{0, 1, 4096, 3<<20 + 7} {
		file, data := filepath.Join(t.TempDir(), "a"), bytes.Repeat([]byte("abcdefg"), size/7+1)[:size]
		if err := os.WriteFile(file, data, 0o644); err != nil {
			t.Fatal(err)
		}
		want := sha256.Sum256(data)
		if got, err := DiskSum(file); err != nil || !bytes.Equal(got, want[:]) {
			t.Errorf("%d bytes: %x, %v", size, got, err)
		}
	}
}

func TestFreeSpace(t *testing.T) {
	n, err := FreeSpace(filepath.Join(t.TempDir(), "not there yet"))
	if err != nil || n <= 0 {
		t.Error(n, err)
	}
}

func TestCheckSource(t *testing.T) {
	base := t.TempDir()
	dir := filepath.Join(base, norm.NFD.String("Été"))
	os.Mkdir(dir, 0o755)
	link := filepath.Join(base, "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	real, volume, err := CheckSource(dir)
	if err != nil || volume != "/" || real != disk.Composed(real) || filepath.Base(real) != "Été" {
		t.Errorf("%q, %q, %v", real, volume, err)
	}
	if got, _, err := CheckSource(link); err != nil || got != real {
		t.Errorf("link: %q, want %q, %v", got, real, err)
	}
	if got, _, err := CheckSource(filepath.Join(base, "ÉTÉ") + "/"); err != nil || got != real {
		t.Logf("a disk where the case matters: %q, %v", got, err)
	}
	if _, _, err := CheckSource(filepath.Join(base, "missing")); err == nil {
		t.Error("a missing folder was accepted")
	}
}

func TestPickedFolder(t *testing.T) {
	for answer, want := range map[string]string{"\n": "", "/\n": "/", "/Volumes/My disk/\n": "/Volumes/My disk", "/a \n": "/a "} {
		if got := pickedFolder(answer); got != want {
			t.Errorf("%q: %q, want %q", answer, got, want)
		}
	}
}

// Chrome must show the page at once, and not offer to be the default browser.
func TestChromeWindow(t *testing.T) {
	args := chromeWindow("/Applications/Google Chrome.app", "http://127.0.0.1:1/?token=x")
	at := slices.Index(args, "--args")
	if at < 0 || !slices.Equal(args[:at], []string{"-n", "-a", "/Applications/Google Chrome.app"}) {
		t.Fatalf("%q", args)
	}
	for _, want := range []string{"--no-first-run", "--no-default-browser-check", "--incognito", "--app=http://127.0.0.1:1/?token=x"} {
		if !slices.Contains(args[at:], want) {
			t.Errorf("%s is missing: %q", want, args)
		}
	}
}
