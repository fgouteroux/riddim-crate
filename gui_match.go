package main

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
)

type trackRow struct {
	Path       string  `json:"path"`
	Title      string  `json:"title"`
	Artist     string  `json:"artist"`
	BPM        float64 `json:"bpm"`
	Key        string  `json:"key"`
	Riddim     string  `json:"riddim"`
	Version    string  `json:"version"`
	Words      string  `json:"words"`
	SameRiddim bool    `json:"sameRiddim"`
	GoodKey    bool    `json:"goodKey"`
	Gap        float64 `json:"gap,omitempty"` // tempo to add, in the live tab
}

func newRow(t *track) trackRow {
	return trackRow{Path: t.path, Title: t.title, Artist: t.artist, BPM: math.Round(t.bpm*100) / 100, Key: t.key, Riddim: t.riddim, Version: t.version, Words: t.words}
}

func (g *gui) matchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/index", api(g.readMusic))
	mux.HandleFunc("POST /api/progress", api(func(request) (any, error) {
		return map[string]int64{"done": g.progress.done.Load(), "total": g.progress.total.Load()}, nil
	}))
	mux.HandleFunc("POST /api/search", api(g.search))
	mux.HandleFunc("POST /api/match", api(g.match))
	mux.HandleFunc("POST /api/live", api(g.live))
	mux.HandleFunc("POST /api/live-next", api(g.liveNext))
	mux.HandleFunc("POST /api/mini", api(func(req request) (any, error) {
		return struct{}{}, g.mini.set(req.Mini, req.Place)
	}))
	mux.HandleFunc("POST /api/show-serato", api(func(request) (any, error) {
		return struct{}{}, showSerato()
	}))
	mux.HandleFunc("POST /api/save-matches", api(g.saveMatches))
	mux.HandleFunc("POST /api/save-auto", api(g.saveAuto))
	mux.HandleFunc("POST /api/auto-tracks", api(g.autoTracks))
	mux.HandleFunc("POST /api/duplicates", api(g.duplicates))
	mux.HandleFunc("POST /api/copy-details", api(g.copyDetails))
	mux.HandleFunc("POST /api/compare-copies", api(g.compareCopies))
	mux.HandleFunc("POST /api/review-copies", api(g.reviewCopies))
	mux.HandleFunc("POST /api/bin-room", api(g.room))
	mux.HandleFunc("POST /api/remove-copies", api(g.removeCopies))
	mux.HandleFunc("POST /api/reveal", api(g.reveal))
	mux.HandleFunc("POST /api/problems", api(g.problems))
	mux.HandleFunc("POST /api/remove-problems", api(g.removeProblems))
	mux.HandleFunc("POST /api/rekordbox", api(g.exportRekordbox))
	mux.HandleFunc("POST /api/reveal-export", api(g.revealExport))
	mux.HandleFunc("POST /api/set", api(g.buildSet))
	mux.HandleFunc("POST /api/folders", api(g.folders))
	mux.HandleFunc("POST /api/folder-tracks", api(g.folderTracks))
	mux.HandleFunc("POST /api/set-replace", api(g.replaceInSet))
	mux.HandleFunc("POST /api/save-set", api(g.saveSet))
}

// readMusic reads the tags; the other functions below use its result.
func (g *gui) readMusic(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	return g.refreshIndex(req)
}

func (g *gui) refreshIndex(req request) (any, error) {
	if req.Source == "" {
		return nil, errors.New("choose a music folder first")
	}
	source, _, err := checkSource(req.Source)
	if err != nil {
		return nil, err
	}
	old := g.music
	if old != nil && old.source != source {
		old = nil
	}
	x, err := buildIndex(source, old, &g.progress)
	if err != nil {
		return nil, err
	}
	g.music = x
	bpm, key, unread := 0, 0, 0
	for _, t := range x.tracks {
		if t.bpm > 0 {
			bpm++
		}
		if t.key != "" {
			key++
		}
		if !t.read {
			unread++
		}
	}
	rows := func(folders []folder) []crateRow {
		out := []crateRow{}
		for _, f := range folders {
			if len(f.tracks) > 0 {
				out = append(out, crateRow{Crate: f.crate, Total: len(f.tracks)})
			}
		}
		return out
	}
	return map[string]any{"tracks": len(x.tracks), "bpm": bpm, "key": key, "unread": unread,
		"bpmCrates": rows(x.bpmCrates()), "analyzeCrates": rows(x.analyzeCrates())}, nil
}

// ready returns the music that was read, and the chosen track if there is one.
func (g *gui) ready(req request) (*index, *track, error) {
	if g.music == nil {
		return nil, nil, errors.New("the music has not been read yet")
	}
	source, _, err := checkSource(req.Source)
	if err != nil {
		return nil, nil, err
	}
	if g.music.source != source {
		return nil, nil, errors.New("the music folder has changed: read it again")
	}
	if req.Track == "" {
		return g.music, nil, nil
	}
	t := g.music.byPath[req.Track]
	if t == nil {
		return nil, nil, errors.New("track not found")
	}
	return g.music, t, nil
}

func (g *gui) search(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	rows, others := []trackRow{}, []trackRow{}
	for _, t := range x.find(req.Query, 60, req.Folders) {
		rows = append(rows, newRow(t))
	}
	for _, t := range x.find(req.Query, 60, req.Folders.others()) {
		others = append(others, newRow(t))
	}
	return map[string]any{"rows": rows, "others": others}, nil
}

func (g *gui) match(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, t, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, errors.New("choose a track first")
	}
	found := x.matches(t, filter{gap: req.Gap, riddim: req.SameRiddim, key: req.GoodKey, words: req.Words, without: req.Without, folders: req.Folders})
	total := len(found)
	rows := []trackRow{}
	for _, m := range found[:min(total, 200)] {
		r := newRow(m.track)
		r.SameRiddim, r.GoodKey = m.sameRiddim, m.goodKey
		rows = append(rows, r)
	}
	return map[string]any{"rows": rows, "total": total}, nil
}

func (g *gui) saveMatches(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, t, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	if t == nil || len(req.Tracks) == 0 {
		return nil, errors.New("no track selected")
	}
	for _, p := range req.Tracks {
		if x.byPath[p] == nil {
			return nil, errors.New("track not found")
		}
	}
	return g.save("save matches", req, func(target string) ([]step, error) { return matchSteps(t, req.Tracks, target) })
}

// autoTracks lists the tracks of one automatic crate, without saving it.
func (g *gui) autoTracks(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	var folders []folder
	switch req.Kind {
	case "bpm":
		folders = x.bpmCrates()
	case "analyze":
		folders = x.analyzeCrates()
	}
	for _, f := range folders {
		if f.crate != req.Crate {
			continue
		}
		rows := []trackRow{}
		for _, p := range f.tracks {
			rows = append(rows, newRow(x.byPath[p]))
		}
		if req.Kind == "bpm" {
			sort.SliceStable(rows, func(i, j int) bool { return rows[i].BPM < rows[j].BPM })
		}
		return map[string]any{"rows": rows}, nil
	}
	return nil, errors.New("crate not found")
}

// saveAuto reads the files again before writing, as Serato may have analyzed
// some of them in the meantime.
func (g *gui) saveAuto(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	var folders []folder
	switch req.Kind {
	case "bpm":
		folders = g.music.bpmCrates()
	case "analyze":
		folders = g.music.analyzeCrates()
	case "duplicates":
		folders = g.music.duplicates(&g.progress).crates()
	case "problems":
		folders = problemCrates(g.music.problems(&g.progress))
	default:
		return nil, errors.New("unknown kind of crate")
	}
	return g.save("save automatic crates ("+req.Kind+")", req, func(target string) ([]step, error) { return replaceSteps(folders, target) })
}

func (g *gui) save(action string, req request, steps func(target string) ([]step, error)) (any, error) {
	_, volume, err := checkSource(req.Source)
	if err != nil {
		return nil, err
	}
	j, err := destination(volume, g.initial.out)
	if err != nil {
		return nil, err
	}
	if j.steps, err = steps(j.target); err != nil {
		return nil, err
	}
	backup, err := g.log.run(action, j, "music", req.Source)
	if err != nil {
		if backup != "" {
			err = fmt.Errorf("%w (backup: %s)", err, backup)
		}
		return nil, err
	}
	last := j.steps[len(j.steps)-1]
	return map[string]any{"crates": len(j.steps), "last": last.crate, "backup": backup}, nil
}
