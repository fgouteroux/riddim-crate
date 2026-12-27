package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
)

// removeCopies moves copies of a recording to the Recycle Bin (kind "same"), or
// other recordings of the same title (kind "title"). One file always stays, and
// takes the place of the others in the crates. The crates are written first: if
// the program stops halfway, they only name files that are still there.
func (g *gui) removeCopies(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.recycle == nil {
		return nil, errors.New("files cannot be removed in test mode")
	}
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	if len(req.Tracks) == 0 {
		return nil, errors.New("no track selected")
	}
	if err := g.checkClosed(); err != nil {
		return nil, err
	}
	asked := map[*track]bool{}
	for _, p := range req.Tracks {
		t := x.byPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		asked[t] = true
	}

	d := x.duplicates(&g.progress)
	all := d.same
	if req.Kind == "title" {
		all = d.title
	}
	volume := filepath.VolumeName(x.source)
	file := func(t *track) string { return volume + `\` + filepath.FromSlash(t.path) }
	var groups [][]*track
	var gone []*track // in the order of the groups
	size := int64(0)
	for _, group := range all {
		n := 0
		for _, t := range group {
			if asked[t] {
				gone = append(gone, t)
				size += t.size
				n++
			}
		}
		if n == 0 {
			continue
		}
		if n == len(group) {
			return nil, fmt.Errorf("one copy of %s must stay", path.Base(group[0].path))
		}
		for _, t := range group {
			// the file may have been replaced since the search
			if info, err := os.Lstat(file(t)); err != nil || info.Size() != t.size || !info.ModTime().Equal(t.mod) {
				return nil, fmt.Errorf("%s has changed since the check. Open this tab again", path.Base(t.path))
			}
		}
		groups = append(groups, group)
	}
	if len(gone) != len(asked) {
		return nil, errors.New("one of these files has no copy any more. Open this tab again")
	}
	// Windows deletes the oldest files of a full Recycle Bin for good
	room, err := g.binRoom(volume)
	if err != nil {
		return nil, err
	}
	if size > room {
		return nil, fmt.Errorf("these files take %.1f GB, and there is room for %.1f GB in the Recycle Bin: remove fewer files at a time, or empty it first", float64(size)/(1<<30), float64(room)/(1<<30))
	}

	if req.Kind != "title" {
		if groups, err = identical(context.Background(), volume+`\`, groups, &g.progress); err != nil {
			return nil, err
		}
	}
	stays := map[*track]*track{} // the best file left, for those that go
	for _, group := range groups {
		var best *track
		for _, t := range group {
			if !asked[t] && (best == nil || better(t, best)) {
				best = t
			}
		}
		for _, t := range group {
			if asked[t] && best != nil {
				stays[t] = best
			}
		}
	}

	type failure struct {
		Name  string `json:"name"`
		Error string `json:"error"`
	}
	failed := []failure{}
	action := "remove copies"
	if req.Kind == "title" {
		action = "remove other recordings of a title"
	}
	e, err := g.log.begin(action, "music", x.source, "files", len(gone))
	if err != nil {
		return nil, err
	}
	instead := map[string]string{}
	for _, t := range gone {
		if stays[t] == nil {
			const reason = "the sound is not exactly the same as in the copy that stays"
			e.add("NOT REMOVED", "file", file(t), "reason", reason)
			failed = append(failed, failure{path.Base(t.path), reason})
			continue
		}
		instead[pathKey(t.path)] = stays[t].path
	}
	j, err := destination(volume, g.initial.out)
	if err != nil {
		e.end(err)
		return nil, err
	}
	if j.steps, err = changeCrates(j.target, func(crate []byte) ([]byte, int, error) { return replaceTracks(crate, instead) }); err != nil {
		e.end(err)
		return nil, fmt.Errorf("the crates could not be updated, so no file was removed: %w", err)
	}
	backup, err := j.execute(e)
	if err != nil {
		e.end(err)
		return nil, fmt.Errorf("the crates could not be updated, so no file was removed: %w", err)
	}

	moved, freed := 0, int64(0)
	g.progress.done.Store(0)
	g.progress.total.Store(int64(len(gone)))
	for _, t := range gone {
		if stays[t] != nil {
			if e.broken() {
				failed = append(failed, failure{path.Base(t.path), "the log can no longer be written"})
			} else if err := g.recycle(file(t)); err != nil {
				e.add("NOT REMOVED", "file", file(t), "reason", errText(err))
				failed = append(failed, failure{path.Base(t.path), errText(err)})
			} else {
				e.add("REMOVED to the Recycle Bin", "file", file(t), "bytes", t.size, "kept", file(stays[t]))
				moved++
				freed += t.size
			}
		}
		g.progress.done.Add(1)
	}
	e.end(nil, "removed", moved, "not removed", len(failed), "bytes", freed)
	return map[string]any{"moved": moved, "size": freed, "failed": failed, "crates": len(j.steps), "backup": backup}, nil
}
