package main

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// playRow is one line of the history of Serato: a track sent to a deck.
type playRow struct {
	trackRow
	ID     int64 `json:"id"`
	Deck   int   `json:"deck"`
	Start  int64 `json:"start"` // Unix time
	Ended  bool  `json:"ended"`
	Played bool  `json:"played"`

	track *track
}

// An evening is a session that Serato has not closed yet.
const historyQuery = `SELECT id, deck, start_time, ifnull(end_time, -1) > 0, played, portable_id, artist, name, bpm, key
FROM history_entry
WHERE session_id = (SELECT id FROM history_session WHERE ifnull(end_time, -1) <= 0 ORDER BY id DESC LIMIT 1)
ORDER BY id DESC LIMIT 500`

// readHistory returns the tracks of the evening, the last one first. A session
// that was not closed, after a crash, is too old to be this one.
func readHistory(database string, now time.Time) ([]playRow, error) {
	rows, err := querySQL(filepath.Join(database, "master.sqlite"), sqlReadOnly, historyQuery)
	if err != nil {
		return nil, fmt.Errorf("cannot read the history of Serato: %w", err)
	}
	out := []playRow{}
	for _, r := range rows {
		p := playRow{Ended: r[3] == "1", Played: r[4] == "1"}
		p.ID, _ = strconv.ParseInt(r[0], 10, 64)
		p.Deck, _ = strconv.Atoi(r[1])
		p.Start, _ = strconv.ParseInt(r[2], 10, 64)
		t := &track{path: r[5]}
		t.artist, t.title, t.key = r[6], r[7], camelot(r[9])
		if bpm, err := strconv.ParseFloat(r[8], 64); err == nil && bpm > 0 {
			t.bpm = bpm
		}
		p.track = t
		out = append(out, p)
	}
	if len(out) > 0 && now.Sub(time.Unix(out[0].Start, 0)) > 12*time.Hour {
		return []playRow{}, nil
	}
	return out, nil
}

// known completes a track of the history with what was read in the music
// folder. The track can also come from elsewhere.
func (x *index) known(t *track) *track {
	if o := x.byPath[t.path]; o != nil {
		if (o.bpm > 0 || t.bpm == 0) && (o.key != "" || t.key == "") {
			return o
		}
		c := *o // Serato has analyzed it since then
		if c.bpm == 0 {
			c.bpm = t.bpm
		}
		if c.key == "" {
			c.key = t.key
		}
		return &c
	}
	c := *t
	if c.bpm == 0 || c.title == "" { // Serato does not always write them
		if f := readTrack(filepath.VolumeName(x.source), c.path); f != nil {
			c.artist, c.title = cmp.Or(c.artist, f.artist), cmp.Or(c.title, f.title)
			c.bpm, c.key = cmp.Or(c.bpm, f.bpm), cmp.Or(c.key, f.key)
		}
	}
	if c.title == "" {
		c.title = strings.TrimSuffix(path.Base(c.path), path.Ext(c.path))
	}
	c.riddim = riddimOf(path.Dir(c.path))
	c.version, c.words = versionOf(&c), wordsOf(&c)
	return &c
}

// evening reads the history, only while Serato is open: opening its database
// at another time could leave files next to it.
func (g *gui) evening(x *index) ([]playRow, error) {
	if g.checkClosed() == nil {
		return nil, errors.New("Serato is closed")
	}
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	rows, err := readHistory(l.database, time.Now())
	if err != nil {
		return nil, err
	}
	for i := range rows {
		rows[i].track = x.known(rows[i].track)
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
	song := func(t *track) string {
		s := sameSong(t)
		if strings.HasSuffix(s, "\x00") { // the title is only between brackets
			s += pathKey(t.title)
		}
		return s
	}
	var from *track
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
	found := x.matches(from, filter{gap: req.Gap, key: req.GoodKey, words: req.Words, without: req.Without})
	out := []trackRow{}
	for _, m := range found {
		if done[song(m.track)] {
			continue
		}
		done[song(m.track)] = true
		r := newRow(m.track)
		r.SameRiddim, r.GoodKey = m.sameRiddim, m.goodKey
		if m.gap >= 0 {
			r.Gap = math.Round(gapFrom(from.bpm, m.bpm)*10) / 10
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
