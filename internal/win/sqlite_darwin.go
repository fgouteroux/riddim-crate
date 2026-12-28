package win

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	SQLReadOnly = 1
	SQLCreate   = 2 | 4 // read, write and create: only for tests
)

// QuerySQL runs one statement on a database, with the sqlite3 command of macOS,
// which closes it at once, so that Serato is never kept waiting. Every value
// comes as text, "" for a null.
func QuerySQL(file string, mode uintptr, query string) ([][]string, error) {
	file, err := filepath.Abs(file) // it cannot be taken for an option
	if err != nil {
		return nil, err
	}
	// without the settings of the user, which could change the answer
	args := []string{"-init", "/dev/null", "-batch", "-bail", "-json", "-cmd", ".timeout 300"}
	if mode == SQLReadOnly {
		args = append(args, "-readonly")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/sqlite3", append(args, file, query)...)
	var out, failed bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &failed
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("SQLite: %s", strings.TrimPrefix(firstLine(failed.Bytes(), err), "Error: "))
	}
	return readRows(out.Bytes())
}

// readRows reads a list of objects, whose values must stay in order.
func readRows(data []byte) ([][]string, error) {
	rows := [][]string{}
	if len(bytes.TrimSpace(data)) == 0 { // no line
		return rows, nil
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.UseNumber()
	var row []string
	depth, name := 0, false // name: the next text is the one of a column
	for {
		token, err := d.Token()
		if err != nil {
			return nil, fmt.Errorf("SQLite: unexpected answer: %w", err)
		}
		switch v := token.(type) {
		case json.Delim:
			switch v {
			case '[':
				depth++
			case '{':
				depth++
				row, name = []string{}, true
			case '}':
				depth--
				rows = append(rows, row)
			case ']':
				return rows, nil
			}
			if depth > 2 {
				return nil, errors.New("SQLite: unexpected answer")
			}
			continue
		case string:
			if !name {
				row = append(row, v)
			}
		case json.Number:
			row = append(row, number(v.String()))
		case nil:
			row = append(row, "")
		default:
			return nil, errors.New("SQLite: unexpected answer")
		}
		name = !name
	}
}

// number writes a real number as SQLite does in a text: the command gives more
// digits, such as 121.92000000000000614.
func number(s string) string {
	if !strings.ContainsAny(s, ".eE") {
		return s
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return s
	}
	if s = strconv.FormatFloat(f, 'g', 15, 64); !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return s
}
