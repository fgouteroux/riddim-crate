package gui

import (
	"errors"
	"path/filepath"

	"riddim-crate/internal/music"
	"riddim-crate/internal/win"
)

type copyRow struct {
	Path    string  `json:"path"`
	Artist  string  `json:"artist"`
	Title   string  `json:"title"`
	BPM     float64 `json:"bpm"`
	Size    int64   `json:"size"`
	Version string  `json:"version"`
	Words   string  `json:"words"`
	Key     string  `json:"key"`
	Cues    int     `json:"cues"`
	Best    bool    `json:"best"` // the copy to keep
}

type pairRow struct {
	A      string `json:"a"`
	B      string `json:"b"`
	Shared int    `json:"shared"`
	TotalA int    `json:"totalA"`
	TotalB int    `json:"totalB"`
}

func (g *gui) duplicates(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	d := g.music.Duplicates(&g.progress)
	rows := func(groups [][]*music.Track) [][]copyRow {
		out := make([][]copyRow, len(groups))
		for i, group := range groups {
			best := group[0]
			for _, t := range group {
				if music.Better(t, best) {
					best = t
				}
			}
			for _, t := range group {
				r := newRow(t)
				out[i] = append(out[i], copyRow{t.Path, t.Artist, t.Title, r.BPM, t.Size, t.Version, t.Words, t.Key, t.CueCount, t == best})
			}
		}
		return out
	}
	pairs := []pairRow{}
	for _, p := range d.Folders {
		pairs = append(pairs, pairRow{p.A, p.B, p.Shared, p.TotalA, p.TotalB})
	}
	return map[string]any{"same": rows(d.Same), "title": rows(d.Title), "folders": pairs, "wasted": d.Wasted,
		"tracks": len(g.music.Tracks)}, nil
}

// reveal shows a track in the Windows Explorer.
func (g *gui) reveal(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, t, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, errors.New("choose a track first")
	}
	return struct{}{}, win.ShowInExplorer(filepath.VolumeName(x.Source) + `\` + filepath.FromSlash(t.Path))
}
