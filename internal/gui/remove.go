package gui

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"

	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
)

// removeProblems moves files to the Recycle Bin, then takes them out of the
// crates. Only files whose sound has a problem are accepted.
func (g *gui) removeProblems(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.recycle == nil {
		return nil, errors.New("files cannot be removed in test mode")
	}
	x, file, err := g.badFiles(req)
	if err != nil {
		return nil, err
	}
	j, err := job.Destination(filepath.VolumeName(x.Source), g.initial.Out)
	if err != nil {
		return nil, err
	}

	gone := map[string]bool{}
	type failure struct {
		Name  string `json:"name"`
		Error string `json:"error"`
	}
	failed := []failure{}
	e, err := g.log.Begin("remove files with a problem", "music", x.Source, "files", len(req.Tracks))
	if err != nil {
		return nil, err
	}
	for _, p := range req.Tracks {
		if gone[serato.PathKey(p)] {
			continue
		}
		if e.Broken() {
			failed = append(failed, failure{path.Base(p), "the log can no longer be written"})
			continue
		}
		t := x.ByPath[p]
		if err := g.recycle(file(p)); err != nil {
			e.Add("NOT REMOVED", "file", file(p), "reason", music.ErrText(err))
			failed = append(failed, failure{path.Base(p), music.ErrText(err)})
			continue
		}
		e.Add("REMOVED to the Recycle Bin", "file", file(p), "bytes", t.Size, "problem", t.Sound.Kind)
		gone[serato.PathKey(p)] = true
	}
	res := map[string]any{"moved": len(gone), "failed": failed, "crates": 0, "backup": "", "crateError": ""}
	if len(gone) == 0 {
		e.End(nil, "removed", 0, "not removed", len(failed))
		return res, nil
	}
	// from here on files have moved: an error must not hide it
	if j.Steps, err = serato.RemoveSteps(gone, j.Target); err == nil {
		var backup string
		backup, err = j.Execute(e)
		res["backup"] = backup
	}
	e.End(err, "removed", len(gone), "not removed", len(failed))
	if err != nil {
		res["crateError"] = err.Error()
	} else {
		res["crates"] = len(j.Steps)
	}
	return res, nil
}

// badFiles checks that the chosen files have a problem in their sound and did not
// change since. It also returns how to get the full path of a track.
func (g *gui) badFiles(req request) (*music.Index, func(string) string, error) {
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, nil, err
	}
	if len(req.Tracks) == 0 {
		return nil, nil, errors.New("no track selected")
	}
	if err := g.checkClosed(); err != nil {
		return nil, nil, err
	}
	volume := filepath.VolumeName(x.Source)
	file := func(p string) string { return volume + `\` + filepath.FromSlash(p) }
	for _, p := range req.Tracks {
		t := x.ByPath[p]
		if t == nil {
			return nil, nil, errors.New("track not found")
		}
		if !t.Checked || t.Sound.Kind == "" {
			return nil, nil, fmt.Errorf("no problem was found in the sound of %s", path.Base(p))
		}
		// the file may have been replaced since it was checked
		if info, err := os.Lstat(file(p)); err != nil || info.Size() != t.Size || !info.ModTime().Equal(t.Mod) {
			return nil, nil, fmt.Errorf("%s has changed since the check. Open this tab again", path.Base(p))
		}
	}
	return x, file, nil
}
