package main

type problemRow struct {
	copyRow
	Problem string `json:"problem"`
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
	found := g.music.problems(&g.progress)
	lists := []problemList{}
	for _, k := range problemKinds {
		l := problemList{ID: k.id, Name: k.name, Rows: []problemRow{}}
		for _, b := range found[k.id] {
			l.Rows = append(l.Rows, problemRow{copyRow{b.path, b.artist, b.title, b.bpm, b.size, b.version, b.words, b.key, b.cueCount, false}, b.text})
		}
		lists = append(lists, l)
	}
	return map[string]any{"kinds": lists, "tracks": len(g.music.tracks)}, nil
}
