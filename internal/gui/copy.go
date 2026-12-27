package gui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

// copyState is the state of the copy that runs in the background.
type copyState struct {
	Running bool              `json:"running"`
	Stage   string            `json:"stage"`
	Done    int64             `json:"done"`
	Total   int64             `json:"total"`
	Error   string            `json:"error"`
	Result  *music.CopyReport `json:"result"`
}

// copyPlan shows what a copy would do. The copies are only estimated here.
func (g *gui) copyPlan(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	x := g.music
	dest, err := music.CheckDest(x.Source, req.Dest, g.initial.Out != "")
	if err != nil {
		return nil, err
	}
	d := x.Duplicates(&g.progress)
	c := music.NewCleanCopy(x, dest, d.Same)
	size, files := c.Todo()
	free, err := win.FreeSpace(dest)
	if err != nil {
		return nil, err
	}
	return map[string]any{"dest": dest, "tracks": len(x.Tracks), "keep": len(c.Files()), "files": files,
		"size": size, "free": free, "saved": d.Wasted, "cues": c.Cues}, nil
}

func (g *gui) copyStart(req request) (any, error) {
	if !g.work.TryLock() {
		return nil, errors.New("another operation is running")
	}
	ctx, cancel := context.WithCancel(context.Background())
	g.mu.Lock()
	g.copy = copyState{Running: true, Stage: "Reading your music"}
	g.cancelCopy = cancel
	g.mu.Unlock()
	go func() {
		defer g.work.Unlock()
		defer cancel()
		r, err := g.runCopy(ctx, req)
		g.mu.Lock()
		defer g.mu.Unlock()
		g.copy.Running, g.copy.Result = false, r
		if errors.Is(err, context.Canceled) {
			g.copy.Error = "Copy stopped. What was copied is kept: start again to continue."
		} else if err != nil {
			g.copy.Error = err.Error()
		}
	}()
	return struct{}{}, nil
}

func (g *gui) stage(s string) {
	g.progress.Done.Store(0)
	g.progress.Total.Store(0)
	g.mu.Lock()
	g.copy.Stage = s
	g.mu.Unlock()
}

func (g *gui) runCopy(ctx context.Context, req request) (r *music.CopyReport, err error) {
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	x := g.music
	dest, err := music.CheckDest(x.Source, req.Dest, g.initial.Out != "")
	if err != nil {
		return nil, err
	}
	e, err := g.log.Begin("clean copy", "music", x.Source, "to", dest)
	if err != nil {
		return nil, err
	}
	defer func() {
		var fields []any
		if r != nil {
			for _, p := range r.Problems {
				e.Add("NOT COPIED", "file", p)
			}
			fields = []any{"copied", r.Copied, "already there", r.Already, "not copied", len(r.Problems)}
		}
		e.End(err, fields...)
	}()
	d := x.Duplicates(&g.progress)
	g.stage("Comparing the copies")
	groups, err := music.Identical(ctx, filepath.VolumeName(x.Source)+`\`, d.Same, &g.progress)
	if err != nil {
		return nil, err
	}
	c := music.NewCleanCopy(x, dest, groups)
	r = &music.CopyReport{Dest: dest, Cues: c.Cues, Problems: []string{}}
	g.stage("Copying and checking")
	ready, err := c.Run(ctx, &g.progress, r)
	if err != nil {
		return r, err
	}
	g.stage("Creating the crates")
	folders, err := c.Crates(ready)
	if err != nil {
		return r, err
	}
	j, err := job.Destination(filepath.VolumeName(dest), g.initial.Out)
	if err != nil {
		return r, err
	}
	if err := serato.Locate(folders, j.Target); err != nil {
		return r, err
	}
	if j.Steps, err = serato.Plan(folders, j.Target, true); err != nil {
		return r, err
	}
	for _, s := range j.Steps {
		if s.Data != nil {
			r.Crates++
		}
	}
	if r.Backup, err = j.Execute(e); err != nil {
		return r, fmt.Errorf("the music is copied, but not the crates: %w. Start again: the files already copied are kept", err)
	}
	return r, nil
}

func (g *gui) copyStatus(request) (any, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.copy
	s.Done, s.Total = g.progress.Done.Load(), g.progress.Total.Load()
	return s, nil
}

func (g *gui) copyStop(request) (any, error) {
	g.stopCopy()
	return struct{}{}, nil
}

// stopCopy also runs when the window closes.
func (g *gui) stopCopy() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.cancelCopy != nil {
		g.cancelCopy()
	}
}
