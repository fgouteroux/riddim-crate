package job

import (
	"errors"
	"os"
	"strings"
	"time"
)

// Operation is what the log says of one operation.
type Operation struct {
	Code   string    `json:"code"`
	Action string    `json:"action"`
	Start  time.Time `json:"start"`
	Fields []Field   `json:"fields"`
	State  string    `json:"state"`  // done, failed, or empty without an end
	Result []Field   `json:"result"` // of the last line
	Lines  []Line    `json:"lines"`  // those between the first and the last

	text string // first and last lines, to search in them
}

type Line struct {
	Time   time.Time `json:"time"`
	Event  string    `json:"event"`
	Fields []Field   `json:"fields"`

	text string
}

// Field is a name and its value.
type Field [2]string

// Read returns the operations of the log, the last one first. Lines that are
// not in the form of write are skipped.
func (l *Journal) Read() ([]*Operation, error) {
	if l == nil {
		return nil, nil
	}
	data, err := os.ReadFile(l.File)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all []*Operation
	byCode := map[string]*Operation{}
	for text := range strings.Lines(string(data)) {
		p := strings.Split(strings.TrimRight(text, "\r\n"), " | ")
		if len(p) < 3 {
			continue
		}
		when, err := time.Parse("2006-01-02 15:04:05.000 -07:00", p[0])
		if err != nil {
			continue
		}
		code, event, fields := p[1], p[2], readFields(p[3:])
		if action, ok := strings.CutPrefix(event, "START "); ok {
			o := &Operation{Code: code, Action: action, Start: when, Fields: fields, Result: []Field{}, text: strings.ToLower(text)}
			byCode[code] = o
			all = append(all, o)
			continue
		}
		o := byCode[code]
		switch {
		case o == nil:
		case event == "DONE" || event == "FAILED":
			o.State, o.Result = strings.ToLower(event), fields
			o.text += strings.ToLower(text)
		default:
			o.Lines = append(o.Lines, Line{when, event, fields, strings.ToLower(text)})
		}
	}
	for i, j := 0, len(all)-1; i < j; i, j = i+1, j-1 {
		all[i], all[j] = all[j], all[i]
	}
	return all, nil
}

func readFields(parts []string) []Field {
	fields := []Field{}
	for _, p := range parts {
		name, value, ok := strings.Cut(p, ": ")
		if !ok && len(fields) > 0 { // the rest of an error message
			fields[len(fields)-1][1] += " | " + p
			continue
		}
		fields = append(fields, Field{name, value})
	}
	return fields
}

// Kinds of lines to look for in the log.
const (
	LogRemoved = "removed"
	LogCrates  = "crates"
	LogFailed  = "failed" // what could not be done
)

func (l Line) is(kind string) bool {
	switch kind {
	case LogRemoved:
		return strings.HasPrefix(l.Event, "REMOVED ")
	case LogCrates:
		return strings.HasPrefix(l.Event, "crate ")
	case LogFailed:
		return strings.HasPrefix(l.Event, "NOT ")
	}
	return true
}

// Filter keeps the lines of the operation that are of this kind and contain
// all the words, and reports whether the operation is worth showing.
func (o *Operation) Filter(kind, query string) bool {
	words := strings.Fields(strings.ToLower(query))
	has := func(text string) bool {
		for _, w := range words {
			if !strings.Contains(text, w) {
				return false
			}
		}
		return true
	}
	lines := []Line{}
	for _, l := range o.Lines {
		if l.is(kind) && has(l.text) {
			lines = append(lines, l)
		}
	}
	o.Lines = lines
	return len(lines) > 0 || has(o.text) && (kind == "" || kind == LogFailed && o.State != "done")
}
