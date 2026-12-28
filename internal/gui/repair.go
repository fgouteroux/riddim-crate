package gui

import (
	"errors"
	"fmt"
	"os"
	"path"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
)

// repairProblems takes MP3 files out of the WAV that surrounds them. Each one
// keeps its name, so the crates stay right, and the original goes to the
// Recycle Bin.
func (g *gui) repairProblems(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.recycle == nil {
		return nil, errors.New("files cannot be repaired in test mode")
	}
	x, file, err := g.badFiles(req)
	if err != nil {
		return nil, err
	}
	size := int64(0)
	for _, p := range req.Tracks {
		if !x.Track(p).Repairable() {
			return nil, fmt.Errorf("%s cannot be repaired", path.Base(p))
		}
		size += x.Track(p).Size
	}
	room, err := g.binRoom(disk.Of(x.Source))
	if err != nil {
		return nil, err
	}
	if size > room {
		return nil, errors.New("there is not enough room for the originals in the Recycle Bin: empty it first")
	}

	type failure struct {
		Name  string `json:"name"`
		Error string `json:"error"`
	}
	done, failed := map[string]bool{}, []failure{}
	e, err := g.log.Begin("repair files", "music", x.Source, "files", len(req.Tracks))
	if err != nil {
		return nil, err
	}
	for _, p := range req.Tracks {
		if done[serato.PathKey(p)] {
			continue
		}
		if e.Broken() {
			failed = append(failed, failure{path.Base(p), "the log can no longer be written"})
			continue
		}
		removed, err := g.repairFile(file(p))
		if removed {
			e.Add("REMOVED to the Recycle Bin", "file", file(p), "bytes", x.Track(p).Size, "problem", x.Track(p).Sound.Kind)
		}
		if err != nil {
			e.Add("NOT REPAIRED", "file", file(p), "reason", music.ErrText(err))
			failed = append(failed, failure{path.Base(p), music.ErrText(err)})
			continue
		}
		e.Add("REPAIRED", "file", file(p))
		done[serato.PathKey(p)] = true
	}
	e.End(nil, "repaired", len(done), "not repaired", len(failed))
	return map[string]any{"repaired": len(done), "failed": failed}, nil
}

// repairFile also tells whether the original went to the Recycle Bin.
func (g *gui) repairFile(file string) (removed bool, err error) {
	repaired, err := music.Unwrap(file)
	if err != nil {
		return false, err
	}
	if err := g.recycle(file); err != nil {
		os.Remove(repaired)
		return false, err
	}
	if _, err := os.Lstat(file); !errors.Is(err, os.ErrNotExist) {
		os.Remove(repaired)
		return false, errors.New("the original is still there")
	}
	if err := os.Rename(repaired, file); err != nil {
		return true, fmt.Errorf("the original is in the Recycle Bin, and the repaired file could not take its name. It is here: %s", repaired)
	}
	disk.DropMark(file)
	return true, nil
}
