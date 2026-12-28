package gui

import (
	"errors"
	"path"
	"sort"
	"strings"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
)

func (g *gui) setOf(req request) (*music.SetBuilder, *music.Track, error) {
	x, first, err := g.ready(req)
	if err != nil {
		return nil, nil, err
	}
	if first == nil {
		return nil, nil, errors.New("choose a first track")
	}
	b, err := x.NewSet(first, music.SetOptions{
		Count: min(max(req.Count, 2), 150), Direction: min(max(req.Direction, -1), 1),
		Gap: min(max(req.Gap, 1), 8), Juggle: min(max(req.Juggle, 1), 20), Folders: req.Folders, Words: req.Words, Without: req.Without, Quality: req.Quality, Seed: req.Seed,
	})
	return b, first, err
}

type folderRow struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Total int    `json:"total"` // tracks, with those of the subfolders
}

// folderTracks lists the tracks that are right in one folder.
func (g *gui) folderTracks(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	rows := []trackRow{}
	for _, t := range x.Tracks {
		if path.Dir(t.Path) == req.Dir {
			rows = append(rows, newRow(t))
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("this folder has no track")
	}
	sort.Slice(rows, func(i, j int) bool { return serato.PathKey(rows[i].Path) < serato.PathKey(rows[j].Path) })
	return map[string]any{"rows": rows}, nil
}

// folders lists the folders of the music, each one after the one above it.
func (g *gui) folders(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	root := x.Root()
	total := map[string]int{root: 0}
	for _, t := range x.Tracks {
		for dir := path.Dir(t.Path); ; dir = path.Dir(dir) {
			total[dir]++
			if dir == root || dir == "." {
				break
			}
		}
	}
	rows := []folderRow{}
	for dir, n := range total {
		rows = append(rows, folderRow{dir, path.Base(dir), n})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i].Path, rows[j].Path
		if (a == root) != (b == root) {
			return a == root
		}
		return strings.ReplaceAll(serato.PathKey(a), "/", "\x00") < strings.ReplaceAll(serato.PathKey(b), "/", "\x00")
	})
	return map[string]any{"rows": rows}, nil
}

// buildSet proposes a whole set.
func (g *gui) buildSet(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	b, first, err := g.setOf(req)
	if err != nil {
		return nil, err
	}
	if len(req.Wanted) > music.MaxWanted {
		return nil, errors.New("too many tracks were chosen for this set")
	}
	var wanted []*music.Track
	for _, p := range req.Wanted {
		t := b.X.ByPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		if t.BPM == 0 {
			return nil, errors.New("this track has no BPM: analyze it in Serato, or choose another one")
		}
		wanted = append(wanted, t)
	}
	set, missed := b.Build(first, wanted...)
	rows, out := []trackRow{}, []trackRow{}
	for _, t := range set {
		rows = append(rows, newRow(t))
	}
	for _, t := range missed {
		out = append(out, newRow(t))
	}
	return map[string]any{"rows": rows, "missed": out, "wanted": b.O.Count}, nil
}

// replaceInSet proposes another track for one place of a set.
func (g *gui) replaceInSet(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	b, _, err := g.setOf(req)
	if err != nil {
		return nil, err
	}
	var set []*music.Track
	for _, p := range req.Tracks {
		t := b.X.ByPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		set = append(set, t)
	}
	if req.Index < 0 || req.Index >= len(set) {
		return nil, errors.New("track not found")
	}
	skip := map[string]bool{}
	for _, p := range req.Skip {
		skip[p] = true
	}
	t := b.Choose(set, req.Index, set[req.Index].BPM, skip)
	if t == nil {
		return nil, errors.New("no other track fits here")
	}
	return newRow(t), nil
}

// crates is the folder where the crates are saved.
func (g *gui) crates(volume string) (string, error) {
	if g.target != nil {
		return g.target(volume)
	}
	j, err := job.Destination(volume, g.initial.Out)
	return j.Target, err
}

// alikeSets looks for saved sets that have most of these tracks. It is only a
// hint: without a library, there is nothing to compare.
func (g *gui) alikeSets(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	var set []*music.Track
	for _, p := range req.Tracks {
		t := x.ByPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		set = append(set, t)
	}
	alike := []music.Alike{}
	if target, err := g.crates(disk.Of(x.Source)); err == nil {
		alike = x.AlikeSets(set, target)
	}
	return map[string]any{"alike": alike}, nil
}

func (g *gui) saveSet(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	if len(req.Tracks) == 0 {
		return nil, errors.New("the set is empty")
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("give the set a name")
	}
	for _, p := range req.Tracks {
		if x.ByPath[p] == nil {
			return nil, errors.New("track not found")
		}
	}
	return g.save("save a set", req, func(target string) ([]serato.Step, error) { return music.SetSteps(req.Name, req.Tracks, target) })
}
