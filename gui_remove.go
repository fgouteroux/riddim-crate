package main

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// removeProblems moves files to the Recycle Bin, then takes them out of the
// crates. Only files whose sound has a problem are accepted.
func (g *gui) removeProblems(req request) (any, error) {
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
	volume := filepath.VolumeName(x.source)
	file := func(p string) string { return volume + `\` + filepath.FromSlash(p) }
	for _, p := range req.Tracks {
		t := x.byPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		if !t.checked || t.sound.kind == "" {
			return nil, fmt.Errorf("no problem was found in the sound of %s", path.Base(p))
		}
		// the file may have been replaced since it was checked
		if info, err := os.Lstat(file(p)); err != nil || info.Size() != t.size || !info.ModTime().Equal(t.mod) {
			return nil, fmt.Errorf("%s has changed since the check. Open this tab again", path.Base(p))
		}
	}
	j, err := destination(volume, g.initial.out)
	if err != nil {
		return nil, err
	}

	gone := map[string]bool{}
	type failure struct {
		Name  string `json:"name"`
		Error string `json:"error"`
	}
	failed := []failure{}
	e, err := g.log.begin("remove files with a problem", "music", x.source, "files", len(req.Tracks))
	if err != nil {
		return nil, err
	}
	for _, p := range req.Tracks {
		if gone[pathKey(p)] {
			continue
		}
		if e.broken() {
			failed = append(failed, failure{path.Base(p), "the log can no longer be written"})
			continue
		}
		t := x.byPath[p]
		if err := g.recycle(file(p)); err != nil {
			e.add("NOT REMOVED", "file", file(p), "reason", errText(err))
			failed = append(failed, failure{path.Base(p), errText(err)})
			continue
		}
		e.add("REMOVED to the Recycle Bin", "file", file(p), "bytes", t.size, "problem", t.sound.kind)
		gone[pathKey(p)] = true
	}
	res := map[string]any{"moved": len(gone), "failed": failed, "crates": 0, "backup": "", "crateError": ""}
	if len(gone) == 0 {
		e.end(nil, "removed", 0, "not removed", len(failed))
		return res, nil
	}
	// from here on files have moved: an error must not hide it
	if j.steps, err = removeSteps(gone, j.target); err == nil {
		var backup string
		backup, err = j.execute(e)
		res["backup"] = backup
	}
	e.end(err, "removed", len(gone), "not removed", len(failed))
	if err != nil {
		res["crateError"] = err.Error()
	} else {
		res["crates"] = len(j.steps)
	}
	return res, nil
}

// removeSteps prepares all the crates of target without some tracks.
func removeSteps(gone map[string]bool, target string) ([]step, error) {
	return changeCrates(target, func(crate []byte) ([]byte, int, error) { return removeTracks(crate, gone) })
}

// changeCrates prepares the crates of target that change alters. It returns the
// new content of a crate, and the number of changes.
func changeCrates(target string, change func([]byte) ([]byte, int, error)) ([]step, error) {
	files, err := os.ReadDir(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var steps []step
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".crate")
		if !ok {
			continue
		}
		s := step{action: complete, crate: name, place: name, file: filepath.Join(target, f.Name())}
		old, err := os.ReadFile(s.file)
		if err != nil {
			return nil, err
		}
		data, n, err := change(old)
		if err != nil || n == 0 {
			continue // an unreadable crate is left alone
		}
		s.data, s.changed = data, n
		steps = append(steps, s)
	}
	return steps, nil
}
