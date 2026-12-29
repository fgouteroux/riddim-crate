package gui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

const (
	topCrate = "Auto - Most played"
	topLimit = 200
)

// topRow is a song with the number of times it was played.
type topRow struct {
	trackRow
	Plays int   `json:"plays"`
	Last  int64 `json:"last"` // Unix time
}

type topList struct {
	Rows    []topRow `json:"rows"`
	Total   int      `json:"total"`
	Since   int64    `json:"since"`   // start of the history, 0 if it is empty
	Missing int      `json:"missing"` // songs that are not in the music folder
}

// A track that was only tried, for less than 30 seconds, was not played. Serato
// only gives the time on the deck, which can be longer than the time played.
const wasPlayed = `played = 1 AND (ifnull(end_time, -1) <= 0 OR end_time - start_time >= 30)`

const playsQuery = `SELECT portable_id, artist, name, start_time FROM history_entry WHERE ` + wasPlayed + ` ORDER BY start_time`

// history reads the whole history. When Serato is closed, a copy is read:
// opening its database could leave files next to it. SQLite can write next to
// the copy, which it needs on a Mac to read it.
func (g *gui) history(query string) ([][]string, error) {
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	dir, mode := l.Database, uintptr(win.SQLReadOnly)
	if g.checkClosed() == nil {
		if dir, err = os.MkdirTemp("", "riddimcrate"); err != nil {
			return nil, err
		}
		defer os.RemoveAll(dir)
		mode = win.SQLReadWrite
		for _, name := range []string{"master.sqlite", "master.sqlite-wal"} { // the second one is there after a crash
			err := copyFile(filepath.Join(l.Database, name), filepath.Join(dir, name))
			if err != nil && (name == "master.sqlite" || !errors.Is(err, os.ErrNotExist)) {
				return nil, fmt.Errorf("cannot read the history of Serato: %w", err)
			}
		}
	}
	rows, err := readSerato(dir, mode, query)
	if err != nil {
		return nil, fmt.Errorf("cannot read the history of Serato: %w", err)
	}
	return rows, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}

func songKey(artist, title string) string { return serato.PathKey(artist + "\x00" + title) }

// finder returns a function that finds the tracks of the history in the music, or
// nil. A file that was moved, or removed as a duplicate, is found again by its
// artist and title, or by its name.
func finder(x *music.Index) func(file, artist, title string) *music.Track {
	bySong, byName := map[string]*music.Track{}, map[string]*music.Track{}
	for _, t := range x.Tracks {
		if k := songKey(t.Artist, t.Title); t.Artist != "" && bySong[k] == nil {
			bySong[k] = t
		}
		if k := serato.PathKey(path.Base(t.Path)); byName[k] == nil {
			byName[k] = t
		}
	}
	return func(file, artist, title string) *music.Track {
		t := x.Track(file)
		if t == nil && artist != "" {
			t = bySong[songKey(artist, title)]
		}
		if t == nil {
			t = byName[serato.PathKey(path.Base(file))]
		}
		return t
	}
}

// mostPlayed counts the plays of each song since a date. Copies of a song count
// together, but not its other versions.
func mostPlayed(x *music.Index, plays [][]string, since time.Time, least int) topList {
	find := finder(x)
	list := topList{Rows: []topRow{}}
	count, missing := map[string]*topRow{}, map[string]bool{}
	var order []*topRow
	for _, p := range plays {
		start, _ := strconv.ParseInt(p[3], 10, 64)
		if list.Since == 0 {
			list.Since = start
		}
		if time.Unix(start, 0).Before(since) {
			continue
		}
		t := find(p[0], p[1], p[2])
		if t == nil {
			missing[p[0]] = true
			continue
		}
		key := t.Path
		if t.Artist != "" {
			key = songKey(t.Artist, t.Title)
		}
		r := count[key]
		if r == nil {
			r = &topRow{trackRow: newRow(t)}
			count[key] = r
			order = append(order, r)
		}
		r.Plays++
		r.Last = start
	}
	list.Missing = len(missing)
	sort.SliceStable(order, func(i, j int) bool {
		if order[i].Plays != order[j].Plays {
			return order[i].Plays > order[j].Plays
		}
		return order[i].Last > order[j].Last
	})
	for _, r := range order {
		if r.Plays < least {
			break
		}
		if list.Total++; len(list.Rows) < topLimit {
			list.Rows = append(list.Rows, *r)
		}
	}
	return list
}

func (g *gui) topOf(x *music.Index, req request) (topList, error) {
	plays, err := g.history(playsQuery)
	if err != nil {
		return topList{}, err
	}
	var since time.Time
	if req.Days > 0 {
		since = time.Now().AddDate(0, 0, -req.Days)
	}
	return mostPlayed(x, plays, since, max(req.Count, 1)), nil
}

func (g *gui) top(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, _, err := g.ready(request{Source: req.Source})
	if err != nil {
		return nil, err
	}
	return g.topOf(x, req)
}

// topFolders is the crate of the songs that the window shows.
func (g *gui) topFolders(req request) ([]serato.Folder, error) {
	list, err := g.topOf(g.music, req)
	if err != nil {
		return nil, err
	}
	if len(list.Rows) == 0 {
		return nil, errors.New("no track selected")
	}
	f := serato.Folder{Crate: topCrate}
	for _, r := range list.Rows {
		f.Tracks = append(f.Tracks, r.Path)
	}
	return []serato.Folder{f}, nil
}
