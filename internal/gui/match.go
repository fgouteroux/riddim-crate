package gui

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"

	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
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
	Kbps       int     `json:"kbps"`
	SameRiddim bool    `json:"sameRiddim"`
	GoodKey    bool    `json:"goodKey"`
	Gap        float64 `json:"gap,omitempty"` // tempo to add, in the live tab
}

func newRow(t *music.Track) trackRow {
	return trackRow{Path: t.Path, Title: t.Title, Artist: t.Artist, BPM: math.Round(t.BPM*100) / 100, Key: t.Key, Riddim: t.Riddim, Version: t.Version, Words: t.Words, Kbps: t.Kbps}
}

func (g *gui) matchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/index", api(g.readMusic))
	mux.HandleFunc("POST /api/progress", api(func(request) (any, error) {
		return map[string]int64{"done": g.progress.Done.Load(), "total": g.progress.Total.Load()}, nil
	}))
	mux.HandleFunc("POST /api/search", api(g.search))
	mux.HandleFunc("POST /api/match", api(g.match))
	mux.HandleFunc("POST /api/live", api(g.live))
	mux.HandleFunc("POST /api/live-next", api(g.liveNext))
	mux.HandleFunc("POST /api/top", api(g.top))
	mux.HandleFunc("POST /api/evenings", api(g.evenings))
	mux.HandleFunc("POST /api/evening", api(g.pastEvening))
	mux.HandleFunc("POST /api/mini", api(func(req request) (any, error) {
		return struct{}{}, g.mini.Set(req.Mini, req.Place)
	}))
	mux.HandleFunc("POST /api/show-serato", api(func(request) (any, error) {
		return struct{}{}, serato.Show()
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
	mux.HandleFunc("POST /api/drag", api(g.drag))
	mux.HandleFunc("POST /api/problems", api(g.problems))
	mux.HandleFunc("POST /api/remove-problems", api(g.removeProblems))
	mux.HandleFunc("POST /api/repair-problems", api(g.repairProblems))
	mux.HandleFunc("POST /api/rekordbox", api(g.exportRekordbox))
	mux.HandleFunc("POST /api/reveal-export", api(g.revealExport))
	mux.HandleFunc("POST /api/set", api(g.buildSet))
	mux.HandleFunc("POST /api/folders", api(g.folders))
	mux.HandleFunc("POST /api/folder-tracks", api(g.folderTracks))
	mux.HandleFunc("POST /api/set-replace", api(g.replaceInSet))
	mux.HandleFunc("POST /api/set-alike", api(g.alikeSets))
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
	source, _, err := win.CheckSource(req.Source)
	if err != nil {
		return nil, err
	}
	old := g.music
	if old != nil && old.Source != source {
		old = nil
	}
	x, err := music.BuildIndex(source, old, &g.progress)
	if err != nil {
		return nil, err
	}
	g.music = x
	bpm, key, unread := 0, 0, 0
	for _, t := range x.Tracks {
		if t.BPM > 0 {
			bpm++
		}
		if t.Key != "" {
			key++
		}
		if !t.Read {
			unread++
		}
	}
	rows := func(folders []serato.Folder) []crateRow {
		out := []crateRow{}
		for _, f := range folders {
			if len(f.Tracks) > 0 {
				out = append(out, crateRow{Crate: f.Crate, Total: len(f.Tracks)})
			}
		}
		return out
	}
	return map[string]any{"tracks": len(x.Tracks), "bpm": bpm, "key": key, "unread": unread,
		"bpmCrates": rows(x.BpmCrates()), "analyzeCrates": rows(x.AnalyzeCrates())}, nil
}

// ready returns the music that was read, and the chosen track if there is one.
func (g *gui) ready(req request) (*music.Index, *music.Track, error) {
	if g.music == nil {
		return nil, nil, errors.New("the music has not been read yet")
	}
	source, _, err := win.CheckSource(req.Source)
	if err != nil {
		return nil, nil, err
	}
	if g.music.Source != source {
		return nil, nil, errors.New("the music folder has changed: read it again")
	}
	if req.Track == "" {
		return g.music, nil, nil
	}
	t := g.music.Track(req.Track)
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
	for _, t := range x.Find(req.Query, 60, req.Folders) {
		rows = append(rows, newRow(t))
	}
	for _, t := range x.Find(req.Query, 60, req.Folders.Others()) {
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
	found := x.Matches(t, music.Filter{Gap: req.Gap, Riddim: req.SameRiddim, Key: req.GoodKey, Words: req.Words, Without: req.Without, Quality: req.Quality, Folders: req.Folders})
	total := len(found)
	rows := []trackRow{}
	for _, m := range found[:min(total, 200)] {
		r := newRow(m.Track)
		r.SameRiddim, r.GoodKey = m.SameRiddim, m.GoodKey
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
	if err := asRead(x, req.Tracks); err != nil {
		return nil, err
	}
	return g.save("save matches", req, func(target string) ([]serato.Step, error) { return music.MatchSteps(t, req.Tracks, target) })
}

// asRead checks that the tracks are in the music, and writes their paths as they
// were read there.
func asRead(x *music.Index, tracks []string) error {
	for i, p := range tracks {
		t := x.Track(p)
		if t == nil {
			return errors.New("track not found")
		}
		tracks[i] = t.Path
	}
	return nil
}

// autoTracks lists the tracks of one automatic crate, without saving it.
func (g *gui) autoTracks(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	var folders []serato.Folder
	switch req.Kind {
	case "bpm":
		folders = x.BpmCrates()
	case "analyze":
		folders = x.AnalyzeCrates()
	}
	for _, f := range folders {
		if f.Crate != req.Crate {
			continue
		}
		rows := []trackRow{}
		for _, p := range f.Tracks {
			rows = append(rows, newRow(x.Track(p)))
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
	var folders []serato.Folder
	switch req.Kind {
	case "bpm":
		folders = g.music.BpmCrates()
	case "analyze":
		folders = g.music.AnalyzeCrates()
	case "duplicates":
		folders = g.music.Duplicates(&g.progress).Crates()
	case "problems":
		folders = music.ProblemCrates(g.music.Problems(&g.progress))
	case "top":
		var err error
		if folders, err = g.topFolders(req); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("unknown kind of crate")
	}
	return g.save("save automatic crates ("+req.Kind+")", req, func(target string) ([]serato.Step, error) { return serato.ReplaceSteps(folders, target) })
}

func (g *gui) save(action string, req request, steps func(target string) ([]serato.Step, error)) (any, error) {
	_, volume, err := win.CheckSource(req.Source)
	if err != nil {
		return nil, err
	}
	j, err := job.Destination(volume, g.initial.Out)
	if err != nil {
		return nil, err
	}
	if j.Steps, err = steps(j.Target); err != nil {
		return nil, err
	}
	backup, err := g.log.Run(action, j, "music", req.Source)
	if err != nil {
		if backup != "" {
			err = fmt.Errorf("%w (backup: %s)", err, backup)
		}
		return nil, err
	}
	last := j.Steps[len(j.Steps)-1]
	return map[string]any{"crates": len(j.Steps), "last": last.Crate, "backup": backup}, nil
}
