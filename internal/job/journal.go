package job

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Journal is the log of everything that RiddimCrate changes. Lines are only ever
// added to it. A nil journal records nothing.
type Journal struct {
	File string
	mu   sync.Mutex
}

const JournalName = "riddimcrate-log.txt"

// NewJournal returns the log, which is next to the preferences. In test mode,
// that of the user is left alone.
func NewJournal(out string) *Journal {
	file := SettingsFile(out)
	if file == "" {
		return nil
	}
	log, old := filepath.Join(filepath.Dir(file), JournalName), filepath.Join(filepath.Dir(file), "cratemate-log.txt")
	if Exists(old) && !Exists(log) && os.Rename(old, log) != nil {
		log = old
	}
	return &Journal{File: log}
}

// write adds one line: the time, the operation, the event, then names and
// values. A | cannot be in the name of a file, so the line is easy to split.
func (l *Journal) write(op, event string, fields []any) error {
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
	if err := os.MkdirAll(filepath.Dir(l.File), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(l.File, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.String())
	return errors.Join(err, f.Close())
}

// entry is one operation in the log: its lines carry the same code, from START
// to DONE or FAILED. An operation without an end was interrupted.
type entry struct {
	log *Journal
	op  string
	err error // first line that could not be written
}

// Begin must be called before anything is changed. Without a log, nothing is.
func (l *Journal) Begin(action string, fields ...any) (*entry, error) {
	if l == nil {
		return nil, nil
	}
	e := &entry{log: l, op: rand.Text()[:6]}
	if err := l.write(e.op, "START "+action, fields); err != nil {
		return nil, fmt.Errorf("the log could not be written, so nothing was changed: %w", err)
	}
	return e, nil
}

func (e *entry) Add(event string, fields ...any) {
	if e == nil {
		return
	}
	if err := e.log.write(e.op, event, fields); err != nil && e.err == nil {
		e.err = err
	}
}

// Broken reports whether a line is missing.
func (e *entry) Broken() bool { return e != nil && e.err != nil }

func (e *entry) End(err error, fields ...any) {
	if err != nil {
		e.Add("FAILED", append(fields, "error", err)...)
		return
	}
	e.Add("DONE", fields...)
}

// Run executes a job as one operation of the log.
func (l *Journal) Run(action string, j Job, fields ...any) (string, error) {
	e, err := l.Begin(action, append(fields, "crates in", j.Target)...)
	if err != nil {
		return "", err
	}
	backup, err := j.Execute(e)
	e.End(err)
	return backup, err
}
