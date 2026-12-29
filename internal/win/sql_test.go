package win

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFrozen(t *testing.T) {
	for file, want := range map[string]string{
		"/Users/me/It's 100% #1?/é.sqlite": "file:///Users/me/It%27s%20100%25%20%231%3F/%C3%A9.sqlite?immutable=1",
		"E:/Serato/master.sqlite":          "file:///E:/Serato/master.sqlite?immutable=1",
	} {
		if got := frozen(file); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	// read for real, with nothing written next to it
	dir := t.TempDir()
	file := filepath.Join(dir, "It's 100% #1 é.sqlite")
	for _, q := range []string{`PRAGMA journal_mode = WAL`, `CREATE TABLE t AS SELECT 5 AS n`, `PRAGMA wal_checkpoint(TRUNCATE)`} {
		if _, err := QuerySQL(file, SQLCreate, q); err != nil {
			t.Fatal(q, err)
		}
	}
	os.Remove(file + "-wal")
	os.Remove(file + "-shm")
	if rows, err := QuerySQL(file, SQLFrozen, `SELECT n FROM t`); err != nil || len(rows) != 1 || rows[0][0] != "5" {
		t.Error(rows, err)
	}
	if _, err := QuerySQL(file, SQLFrozen, `DELETE FROM t`); err == nil {
		t.Error("the file can be changed")
	}
	if list, _ := os.ReadDir(dir); len(list) != 1 {
		t.Error(list)
	}
}
