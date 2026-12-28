package gui

import (
	"riddim-crate/internal/music"
)

type problemRow struct {
	copyRow
	Problem string `json:"problem"`
	Repair  bool   `json:"repair"`
}

type problemList struct {
	ID   string       `json:"id"`
	Name string       `json:"name"`
	Rows []problemRow `json:"rows"`
}

func (g *gui) problems(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	found := g.music.Problems(&g.progress)
	lists := []problemList{}
	for _, k := range music.ProblemKinds {
		l := problemList{ID: k.ID, Name: k.Name, Rows: []problemRow{}}
		for _, b := range found[k.ID] {
			l.Rows = append(l.Rows, problemRow{copyRow{b.Path, b.Artist, b.Title, b.BPM, b.Size, b.Version, b.Words, b.Key, b.CueCount, false}, b.Text, k.ID == "type" && b.Repairable()})
		}
		lists = append(lists, l)
	}
	return map[string]any{"kinds": lists, "tracks": len(g.music.Tracks), "root": g.music.Root()}, nil
}
