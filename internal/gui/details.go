package gui

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"

	"riddim-crate/internal/music"
)

type detailRow struct {
	Path    string  `json:"path"`
	Seconds float64 `json:"seconds"`
	Kbps    int     `json:"kbps"`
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
		t := x.ByPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		row := detailRow{Path: p}
		ext := strings.ToLower(path.Ext(p))
		if ext == ".mp3" || ext == ".m4a" {
			if f, err := os.Open(filepath.VolumeName(x.Source) + `\` + filepath.FromSlash(p)); err == nil {
				if ext == ".mp3" {
					row.Seconds, row.Kbps = music.SoundLength(f, t.Audio)
				} else {
					row.Seconds, row.Kbps = music.M4aLength(f, t.Size)
				}
				f.Close()
			}
		}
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
		t := x.ByPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		group = append(group, t)
	}
	if len(group) < 2 {
		return nil, errors.New("no track selected")
	}
	same, err := music.Identical(context.Background(), filepath.VolumeName(x.Source)+`\`, [][]*music.Track{group}, &g.progress)
	if err != nil {
		return nil, err
	}
	return map[string]any{"same": len(same) == 1 && len(same[0]) == len(group)}, nil
}
