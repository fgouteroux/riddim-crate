package main

import (
	"errors"
	"path/filepath"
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
	d := g.music.duplicates(&g.progress)
	rows := func(groups [][]*track) [][]copyRow {
		out := make([][]copyRow, len(groups))
		for i, group := range groups {
			best := group[0]
			for _, t := range group {
				if better(t, best) {
					best = t
				}
			}
			for _, t := range group {
				r := newRow(t)
				out[i] = append(out[i], copyRow{t.path, t.artist, t.title, r.BPM, t.size, t.version, t.words, t.key, t.cueCount, t == best})
			}
		}
		return out
	}
	pairs := []pairRow{}
	for _, p := range d.folders {
		pairs = append(pairs, pairRow{p.a, p.b, p.shared, p.totalA, p.totalB})
	}
	return map[string]any{"same": rows(d.same), "title": rows(d.title), "folders": pairs, "wasted": d.wasted,
		"tracks": len(g.music.tracks)}, nil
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
	return struct{}{}, showInExplorer(filepath.VolumeName(x.source) + `\` + filepath.FromSlash(t.path))
}
