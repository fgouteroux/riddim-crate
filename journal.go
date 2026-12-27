package main

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows"
)

// journal is the log of everything that RiddimCrate changes. Lines are only ever
// added to it. A nil journal records nothing.
type journal struct {
	file string
	mu   sync.Mutex
}

const journalName = "riddimcrate-log.txt"

// newJournal returns the log, which is next to the preferences. In test mode,
// that of the user is left alone.
func newJournal(out string) *journal {
	file := settingsFile(out)
	if file == "" {
		return nil
	}
	log, old := filepath.Join(filepath.Dir(file), journalName), filepath.Join(filepath.Dir(file), "cratemate-log.txt")
	if exists(old) && !exists(log) && os.Rename(old, log) != nil {
		log = old
	}
	return &journal{file: log}
}

// write adds one line: the time, the operation, the event, then names and
// values. A | cannot be in the name of a file, so the line is easy to split.
func (l *journal) write(op, event string, fields []any) error {
	var b strings.Builder
	b.WriteString(time.Now().Format("2006-01-02 15:04:05.000 -07:00"))
	b.WriteString(" | " + op + " | " + event)
	for i := 0; i+1 < len(fields); i += 2 {
		value := strings.Join(strings.Fields(fmt.Sprint(fields[i+1])), " ")
		if s, ok := fields[i+1].(string); ok && !strings.ContainsAny(s, "\r\n\t") {
			value = s // two spaces in the name of a file are kept
		}
		fmt.Fprintf(&b, " | %v: %s", fields[i], value)
	}
	b.WriteString("\r\n")

	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.MkdirAll(filepath.Dir(l.file), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.String())
	return errors.Join(err, f.Close())
}

// entry is one operation in the log: its lines carry the same code, from START
// to DONE or FAILED. An operation without an end was interrupted.
type entry struct {
	log *journal
	op  string
	err error // first line that could not be written
}

// begin must be called before anything is changed. Without a log, nothing is.
func (l *journal) begin(action string, fields ...any) (*entry, error) {
	if l == nil {
		return nil, nil
	}
	e := &entry{log: l, op: rand.Text()[:6]}
	if err := l.write(e.op, "START "+action, fields); err != nil {
		return nil, fmt.Errorf("the log could not be written, so nothing was changed: %w", err)
	}
	return e, nil
}

func (e *entry) add(event string, fields ...any) {
	if e == nil {
		return
	}
	if err := e.log.write(e.op, event, fields); err != nil && e.err == nil {
		e.err = err
	}
}

// broken reports whether a line is missing.
func (e *entry) broken() bool { return e != nil && e.err != nil }

func (e *entry) end(err error, fields ...any) {
	if err != nil {
		e.add("FAILED", append(fields, "error", err)...)
		return
	}
	e.add("DONE", fields...)
}

// run executes a job as one operation of the log.
func (l *journal) run(action string, j job, fields ...any) (string, error) {
	e, err := l.begin(action, append(fields, "crates in", j.target)...)
	if err != nil {
		return "", err
	}
	backup, err := j.execute(e)
	e.end(err)
	return backup, err
}

// openLog shows the log in Notepad.
func (g *gui) openLog(request) (any, error) {
	if g.log == nil {
		return nil, errors.New("nothing is in the log yet")
	}
	if _, err := os.Stat(g.log.file); errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("nothing is in the log yet")
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(dir, "notepad.exe"), g.log.file)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return struct{}{}, cmd.Process.Release()
}
