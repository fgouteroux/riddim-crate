package gui

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

// playRow is one line of the history of Serato: a track sent to a deck.
type playRow struct {
	trackRow
	ID     int64 `json:"id"`
	Deck   int   `json:"deck"`
	Start  int64 `json:"start"` // Unix time
	Ended  bool  `json:"ended"`
	Played bool  `json:"played"`

	track *music.Track
}

// An evening is a session that Serato has not closed yet.
const historyQuery = `SELECT id, deck, start_time, ifnull(end_time, -1) > 0, played, portable_id, artist, name, bpm, key
FROM history_entry
WHERE session_id = (SELECT id FROM history_session WHERE ifnull(end_time, -1) <= 0 ORDER BY id DESC LIMIT 1)
ORDER BY id DESC LIMIT 500`

// readSerato runs a query on the main database of a folder. While Serato has not
// opened it, it has no file of recent changes next to it, and a Mac can refuse to
// read it because it cannot make one: it is then read as a file that nobody changes.
func readSerato(dir string, mode uintptr, query string) ([][]string, error) {
	file := filepath.Join(dir, "master.sqlite")
	rows, err := win.QuerySQL(file, mode, query)
	if err != nil && mode == win.SQLReadOnly {
		if _, wal := os.Stat(file + "-wal"); errors.Is(wal, os.ErrNotExist) {
			if again, err := win.QuerySQL(file, win.SQLFrozen, query); err == nil {
				return again, nil
			}
		}
	}
	return rows, err
}

// readHistory returns the tracks of the evening, the last one first. A session
// that was not closed, after a crash, is too old to be this one.
func readHistory(database string, now time.Time) ([]playRow, error) {
	rows, err := readSerato(database, win.SQLReadOnly, historyQuery)
	if err != nil {
		return nil, fmt.Errorf("cannot read the history of Serato: %w", err)
	}
	out := []playRow{}
	for _, r := range rows {
		p := playRow{Ended: r[3] == "1", Played: r[4] == "1"}
		p.ID, _ = strconv.ParseInt(r[0], 10, 64)
		p.Deck, _ = strconv.Atoi(r[1])
		p.Start, _ = strconv.ParseInt(r[2], 10, 64)
		t := &music.Track{Path: r[5]}
		t.Artist, t.Title, t.Key = r[6], r[7], music.Camelot(r[9])
		if bpm, err := strconv.ParseFloat(r[8], 64); err == nil && bpm > 0 {
			t.BPM = bpm
		}
		p.track = t
		out = append(out, p)
	}
	if len(out) > 0 && now.Sub(time.Unix(out[0].Start, 0)) > 12*time.Hour {
		return []playRow{}, nil
	}
	return out, nil
}

// evening reads the history, only while Serato is open: opening its database
// at another time could leave files next to it.
func (g *gui) evening(x *music.Index) ([]playRow, error) {
	if g.checkClosed() == nil {
		return nil, errors.New("Serato is closed")
	}
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	rows, err := readHistory(l.Database, time.Now())
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].track = x.Known(rows[i].track)
		rows[i].trackRow = newRow(rows[i].track)
	}
	return rows, nil
}

func (g *gui) live(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, _, err := g.ready(request{Source: req.Source})
	if err != nil {
		return nil, err
	}
	rows, err := g.evening(x)
	if err != nil {
		return nil, err
	}
	return map[string]any{"rows": rows}, nil
}

// liveNext returns the tracks that mix well with one of the evening, without
// the songs that were already played, and with the best version of each.
func (g *gui) liveNext(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, _, err := g.ready(request{Source: req.Source})
	if err != nil {
		return nil, err
	}
	rows, err := g.evening(x)
	if err != nil {
		return nil, err
	}
	song := func(t *music.Track) string {
		s := music.SameSong(t)
		if strings.HasSuffix(s, "\x00") { // the title is only between brackets
			s += serato.PathKey(t.Title)
		}
		return s
	}
	var from *music.Track
	done := map[string]bool{}
	for _, r := range rows {
		if from == nil && r.Path == req.Track {
			from = r.track
		}
		done[song(r.track)] = true
	}
	if from == nil {
		return nil, errors.New("track not found")
	}
	found := x.Matches(from, music.Filter{Gap: req.Gap, Key: req.GoodKey, Words: req.Words, Without: req.Without, Quality: req.Quality})
	out := []trackRow{}
	for _, m := range found {
		if done[song(m.Track)] {
			continue
		}
		done[song(m.Track)] = true
		r := newRow(m.Track)
		r.SameRiddim, r.GoodKey = m.SameRiddim, m.GoodKey
		if m.Gap >= 0 {
			r.Gap = math.Round(gapFrom(from.BPM, m.BPM)*10) / 10
		}
		if out = append(out, r); len(out) == 40 {
			break
		}
	}
	return map[string]any{"rows": out}, nil
}

// gapFrom is what must be added to the tempo a to get b, half and double
// tempos being the same.
func gapFrom(a, b float64) float64 {
	best := b - a
	for _, c := range []float64{2*b - a, b/2 - a} {
		if math.Abs(c) < math.Abs(best) {
			best = c
		}
	}
	return best
}
