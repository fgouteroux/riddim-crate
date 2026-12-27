package main

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The SQLite of Windows is enough to read the database of Serato.
var (
	sqliteDLL     = windows.NewLazySystemDLL("winsqlite3.dll")
	sqliteOpen    = sqliteDLL.NewProc("sqlite3_open_v2")
	sqliteClose   = sqliteDLL.NewProc("sqlite3_close")
	sqliteTimeout = sqliteDLL.NewProc("sqlite3_busy_timeout")
	sqlitePrepare = sqliteDLL.NewProc("sqlite3_prepare_v2")
	sqliteStep    = sqliteDLL.NewProc("sqlite3_step")
	sqliteColumns = sqliteDLL.NewProc("sqlite3_column_count")
	sqliteText    = sqliteDLL.NewProc("sqlite3_column_text")
	sqliteDone    = sqliteDLL.NewProc("sqlite3_finalize")
	sqliteError   = sqliteDLL.NewProc("sqlite3_errmsg")
)

const (
	sqlReadOnly = 1
	sqlCreate   = 2 | 4 // read, write and create: only for tests

	sqlRow = 100
	sqlEnd = 101
)

// querySQL opens a database, runs one statement and closes it at once, so that
// Serato is never kept waiting. Every value comes as text, "" for a null.
func querySQL(file string, mode uintptr, query string) ([][]string, error) {
	if err := sqliteDLL.Load(); err != nil {
		return nil, err
	}
	name, err := windows.BytePtrFromString(file)
	if err != nil {
		return nil, err
	}
	text, err := windows.BytePtrFromString(query)
	if err != nil {
		return nil, err
	}
	var db, stmt uintptr
	r, _, _ := sqliteOpen.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), mode, 0)
	defer func() { sqliteClose.Call(db) }() // needed even if it could not be opened
	if int32(r) != 0 {
		return nil, sqlFailure(db)
	}
	sqliteTimeout.Call(db, 300)
	if r, _, _ = sqlitePrepare.Call(db, uintptr(unsafe.Pointer(text)), ^uintptr(0), uintptr(unsafe.Pointer(&stmt)), 0); int32(r) != 0 {
		return nil, sqlFailure(db)
	}
	defer func() { sqliteDone.Call(stmt) }()
	columns, _, _ := sqliteColumns.Call(stmt)
	rows := [][]string{}
	for {
		switch r, _, _ := sqliteStep.Call(stmt); int32(r) {
		case sqlRow:
			row := make([]string, int32(columns))
			for i := range row {
				p, _, _ := sqliteText.Call(stmt, uintptr(i))
				row[i] = cText(p)
			}
			rows = append(rows, row)
		case sqlEnd:
			return rows, nil
		default:
			return nil, sqlFailure(db)
		}
	}
}

func sqlFailure(db uintptr) error {
	if db == 0 {
		return errors.New("out of memory")
	}
	p, _, _ := sqliteError.Call(db)
	return fmt.Errorf("SQLite: %s", cText(p))
}

// cText copies a text that belongs to SQLite.
func cText(p uintptr) string {
	if p == 0 {
		return ""
	}
	return windows.BytePtrToString(*(**byte)(unsafe.Pointer(&p)))
}
