package gui

import (
	"context"
	"errors"
	"os"
	"path"
	"strings"

	"riddim-crate/internal/music"
)

type detailRow struct {
	Path    string  `json:"path"`
	Seconds float64 `json:"seconds"`
	Kbps    int     `json:"kbps"`
}

// lengthOf returns the length of a track in seconds, and its mean bitrate in
// kbit/s. Both are 0 if they are unknown.
func lengthOf(x *music.Index, t *music.Track) (float64, int) {
	ext := strings.ToLower(path.Ext(t.Path))
	if ext != ".mp3" && ext != ".m4a" {
		return 0, 0
	}
	f, err := os.Open(x.File(t.Path))
	if err != nil {
		return 0, 0
	}
	defer f.Close()
	if ext == ".mp3" {
		return music.SoundLength(f, t.Audio)
	}
	return music.M4aLength(f, t.Size)
}

// copyDetails returns the length and the quality of some tracks.
func (g *gui) copyDetails(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	rows := []detailRow{}
	for _, p := range req.Tracks {
		t := x.Track(p)
		if t == nil {
			return nil, errors.New("track not found")
		}
		row := detailRow{Path: p}
		row.Seconds, row.Kbps = lengthOf(x, t)
		rows = append(rows, row)
	}
	return map[string]any{"rows": rows}, nil
}

// compareCopies compares the whole sound of the copies of a recording.
func (g *gui) compareCopies(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	var group []*music.Track
	for _, p := range req.Tracks {
		t := x.Track(p)
		if t == nil {
			return nil, errors.New("track not found")
		}
		group = append(group, t)
	}
	if len(group) < 2 {
		return nil, errors.New("no track selected")
	}
	same, err := x.Identical(context.Background(), [][]*music.Track{group}, &g.progress)
	if err != nil {
		return nil, err
	}
	return map[string]any{"same": len(same) == 1 && len(same[0]) == len(group)}, nil
}
