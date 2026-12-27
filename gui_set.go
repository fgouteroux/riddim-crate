package main

import (
	"errors"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

func (g *gui) setOf(req request) (*setBuilder, *track, error) {
	x, first, err := g.ready(req)
	if err != nil {
		return nil, nil, err
	}
	if first == nil {
		return nil, nil, errors.New("choose a first track")
	}
	b, err := x.newSet(first, setOptions{
		count: min(max(req.Count, 2), 150), direction: min(max(req.Direction, -1), 1),
		gap: min(max(req.Gap, 1), 8), juggle: min(max(req.Juggle, 1), 20), folders: req.Folders, words: req.Words, without: req.Without, seed: req.Seed,
	})
	return b, first, err
}

type folderRow struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Total int    `json:"total"` // tracks, with those of the subfolders
}

// root returns the music folder as it is written in the paths of the tracks.
func (x *index) root() string {
	root := strings.TrimSuffix(filepath.ToSlash(strings.TrimPrefix(x.source, filepath.VolumeName(x.source)+`\`)), "/")
	if root == "" {
		return "." // a whole drive
	}
	return root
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
	for _, t := range x.tracks {
		if path.Dir(t.path) == req.Dir {
			rows = append(rows, newRow(t))
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("this folder has no track")
	}
	sort.Slice(rows, func(i, j int) bool { return pathKey(rows[i].Path) < pathKey(rows[j].Path) })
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
	root := x.root()
	total := map[string]int{root: 0}
	for _, t := range x.tracks {
		for dir := path.Dir(t.path); ; dir = path.Dir(dir) {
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
		return strings.ReplaceAll(pathKey(a), "/", "\x00") < strings.ReplaceAll(pathKey(b), "/", "\x00")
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
	rows := []trackRow{}
	for _, t := range b.build(first) {
		rows = append(rows, newRow(t))
	}
	return map[string]any{"rows": rows, "wanted": b.o.count}, nil
}

// replaceInSet proposes another track for one place of a set.
func (g *gui) replaceInSet(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	b, _, err := g.setOf(req)
	if err != nil {
		return nil, err
	}
	var set []*track
	for _, p := range req.Tracks {
		t := b.x.byPath[p]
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
	t := b.choose(set, req.Index, set[req.Index].bpm, skip)
	if t == nil {
		return nil, errors.New("no other track fits here")
	}
	return newRow(t), nil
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
		if x.byPath[p] == nil {
			return nil, errors.New("track not found")
		}
	}
	return g.save("save a set", req, func(target string) ([]step, error) { return setSteps(req.Name, req.Tracks, target) })
}
