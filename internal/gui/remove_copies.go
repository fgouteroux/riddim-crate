package gui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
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
	asked := map[*music.Track]bool{}
	for _, p := range req.Tracks {
		t := x.ByPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		asked[t] = true
	}

	d := x.Duplicates(&g.progress)
	all := d.Same
	if req.Kind == "title" {
		all = d.Title
	}
	volume := filepath.VolumeName(x.Source)
	file := func(t *music.Track) string { return volume + `\` + filepath.FromSlash(t.Path) }
	var groups [][]*music.Track
	var gone []*music.Track // in the order of the groups
	size := int64(0)
	for _, group := range all {
		n := 0
		for _, t := range group {
			if asked[t] {
				gone = append(gone, t)
				size += t.Size
				n++
			}
		}
		if n == 0 {
			continue
		}
		if n == len(group) {
			return nil, fmt.Errorf("one copy of %s must stay", path.Base(group[0].Path))
		}
		for _, t := range group {
			// the file may have been replaced since the search
			if info, err := os.Lstat(file(t)); err != nil || info.Size() != t.Size || !info.ModTime().Equal(t.Mod) {
				return nil, fmt.Errorf("%s has changed since the check. Open this tab again", path.Base(t.Path))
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
		if groups, err = music.Identical(context.Background(), volume+`\`, groups, &g.progress); err != nil {
			return nil, err
		}
	}
	stays := map[*music.Track]*music.Track{} // the best file left, for those that go
	for _, group := range groups {
		var best *music.Track
		for _, t := range group {
			if !asked[t] && (best == nil || music.Better(t, best)) {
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
	e, err := g.log.Begin(action, "music", x.Source, "files", len(gone))
	if err != nil {
		return nil, err
	}
	instead := map[string]string{}
	for _, t := range gone {
		if stays[t] == nil {
			const reason = "the sound is not exactly the same as in the copy that stays"
			e.Add("NOT REMOVED", "file", file(t), "reason", reason)
			failed = append(failed, failure{path.Base(t.Path), reason})
			continue
		}
		instead[serato.PathKey(t.Path)] = stays[t].Path
	}
	j, err := job.Destination(volume, g.initial.Out)
	if err != nil {
		e.End(err)
		return nil, err
	}
	if j.Steps, err = serato.ChangeCrates(j.Target, func(crate []byte) ([]byte, int, error) { return serato.ReplaceTracks(crate, instead) }); err != nil {
		e.End(err)
		return nil, fmt.Errorf("the crates could not be updated, so no file was removed: %w", err)
	}
	backup, err := j.Execute(e)
	if err != nil {
		e.End(err)
		return nil, fmt.Errorf("the crates could not be updated, so no file was removed: %w", err)
	}

	moved, freed := 0, int64(0)
	g.progress.Done.Store(0)
	g.progress.Total.Store(int64(len(gone)))
	for _, t := range gone {
		if stays[t] != nil {
			if e.Broken() {
				failed = append(failed, failure{path.Base(t.Path), "the log can no longer be written"})
			} else if err := g.recycle(file(t)); err != nil {
				e.Add("NOT REMOVED", "file", file(t), "reason", music.ErrText(err))
				failed = append(failed, failure{path.Base(t.Path), music.ErrText(err)})
			} else {
				e.Add("REMOVED to the Recycle Bin", "file", file(t), "bytes", t.Size, "kept", file(stays[t]))
				moved++
				freed += t.Size
			}
		}
		g.progress.Done.Add(1)
	}
	e.End(nil, "removed", moved, "not removed", len(failed), "bytes", freed)
	return map[string]any{"moved": moved, "size": freed, "failed": failed, "crates": len(j.Steps), "backup": backup}, nil
}
