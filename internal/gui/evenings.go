package gui

import (
	"path"
	"strconv"
	"strings"

	"riddim-crate/internal/music"
)

// eveningRow is a session of Serato, from its start to its end, in which tracks
// were played.
type eveningRow struct {
	ID     int64 `json:"id"`
	Start  int64 `json:"start"` // Unix time of the first track
	End    int64 `json:"end"`
	Tracks int   `json:"tracks"`
}

// playedRow is a track of an evening.
type playedRow struct {
	trackRow
	Start   int64 `json:"start"`   // Unix time
	Seconds int64 `json:"seconds"` // on the deck, played or not; -1 if Serato wrote no end
	Length  int64 `json:"length"`  // of the file, in seconds, 0 if it is unknown
	Here    bool  `json:"here"`    // in the music folder
}

const eveningsQuery = `SELECT session_id, min(start_time), max(max(start_time, ifnull(end_time, -1))), count(*)
FROM history_entry WHERE ` + wasPlayed + ` GROUP BY session_id ORDER BY min(start_time) DESC`

// evenings lists the evenings of the history, the last one first.
func (g *gui) evenings(request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	rows, err := g.history(eveningsQuery)
	if err != nil {
		return nil, err
	}
	out := []eveningRow{}
	for _, r := range rows {
		var e eveningRow
		e.ID, _ = strconv.ParseInt(r[0], 10, 64)
		e.Start, _ = strconv.ParseInt(r[1], 10, 64)
		e.End, _ = strconv.ParseInt(r[2], 10, 64)
		e.Tracks, _ = strconv.Atoi(r[3])
		out = append(out, e)
	}
	return map[string]any{"rows": out}, nil
}

// pastEvening returns the tracks played in one evening, in their order. Those that
// are not in the music folder are there too, as Serato wrote them, and so are
// those that were only tried: the user chooses.
func (g *gui) pastEvening(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, _, err := g.ready(request{Source: req.Source})
	if err != nil {
		return nil, err
	}
	rows, err := g.history(`SELECT portable_id, artist, name, start_time, bpm, key, ifnull(end_time, -1) FROM history_entry
WHERE session_id = ` + strconv.FormatInt(req.Evening, 10) + ` AND played = 1 ORDER BY start_time, id`)
	if err != nil {
		return nil, err
	}
	find, out := finder(x), []playedRow{}
	for _, r := range rows {
		t := find(r[0], r[1], r[2])
		p := playedRow{Here: t != nil, Seconds: -1}
		if t != nil {
			seconds, _ := lengthOf(x, t)
			p.Length = int64(seconds + 0.5)
		} else {
			t = &music.Track{Path: r[0]}
			t.Artist, t.Title, t.Key = r[1], r[2], music.Camelot(r[5])
			t.BPM, _ = strconv.ParseFloat(r[4], 64)
			if t.Title == "" {
				t.Title = strings.TrimSuffix(path.Base(r[0]), path.Ext(r[0]))
			}
		}
		p.trackRow = newRow(t)
		p.Start, _ = strconv.ParseInt(r[3], 10, 64)
		if end, _ := strconv.ParseInt(r[6], 10, 64); end > 0 {
			p.Seconds = max(end-p.Start, 0)
		}
		out = append(out, p)
	}
	return map[string]any{"rows": out}, nil
}
