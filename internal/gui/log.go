package gui

import (
	"time"

	"riddim-crate/internal/job"
)

const (
	logOperations = 200 // shown at most
	logPage       = 100 // of each operation, before asking for more
)

type loggedOperation struct {
	*job.Operation
	Total int `json:"total"` // lines that match, not only those sent
}

// readLog returns the operations of the log that match the filters or, with the
// code of an operation, its lines from one of them on.
func (g *gui) readLog(req request) (any, error) {
	all, err := g.log.Read()
	if err != nil {
		return nil, err
	}
	var since time.Time
	if req.Days > 0 { // in days, today included
		y, m, d := time.Now().Date()
		since = time.Date(y, m, d-req.Days+1, 0, 0, 0, 0, time.Local)
	}
	found := []loggedOperation{}
	total := 0
	for _, o := range all {
		if req.Op != "" && o.Code != req.Op || o.Start.Before(since) || !o.Filter(req.Kind, req.Query) {
			continue
		}
		total++
		if len(found) == logOperations {
			continue
		}
		x := loggedOperation{o, len(o.Lines)}
		from := 0
		if req.Op != "" {
			from = min(max(req.Index, 0), len(o.Lines))
		}
		o.Lines = o.Lines[from:min(from+logPage, len(o.Lines))]
		found = append(found, x)
	}
	return map[string]any{"operations": found, "total": total, "empty": len(all) == 0}, nil
}
