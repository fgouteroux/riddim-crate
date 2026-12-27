package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
)

// copyState is the state of the copy that runs in the background.
type copyState struct {
	Running bool        `json:"running"`
	Stage   string      `json:"stage"`
	Done    int64       `json:"done"`
	Total   int64       `json:"total"`
	Error   string      `json:"error"`
	Result  *copyReport `json:"result"`
}

// copyPlan shows what a copy would do. The copies are only estimated here.
func (g *gui) copyPlan(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	x := g.music
	dest, err := checkDest(x.source, req.Dest, g.initial.out != "")
	if err != nil {
		return nil, err
	}
	d := x.duplicates(&g.progress)
	c := newCleanCopy(x, dest, d.same)
	size, files := c.todo()
	free, err := freeSpace(dest)
	if err != nil {
		return nil, err
	}
	return map[string]any{"dest": dest, "tracks": len(x.tracks), "keep": len(c.files()), "files": files,
		"size": size, "free": free, "saved": d.wasted, "cues": c.cues}, nil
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
	g.progress.done.Store(0)
	g.progress.total.Store(0)
	g.mu.Lock()
	g.copy.Stage = s
	g.mu.Unlock()
}

func (g *gui) runCopy(ctx context.Context, req request) (r *copyReport, err error) {
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	x := g.music
	dest, err := checkDest(x.source, req.Dest, g.initial.out != "")
	if err != nil {
		return nil, err
	}
	e, err := g.log.begin("clean copy", "music", x.source, "to", dest)
	if err != nil {
		return nil, err
	}
	defer func() {
		var fields []any
		if r != nil {
			for _, p := range r.Problems {
				e.add("NOT COPIED", "file", p)
			}
			fields = []any{"copied", r.Copied, "already there", r.Already, "not copied", len(r.Problems)}
		}
		e.end(err, fields...)
	}()
	d := x.duplicates(&g.progress)
	g.stage("Comparing the copies")
	groups, err := identical(ctx, filepath.VolumeName(x.source)+`\`, d.same, &g.progress)
	if err != nil {
		return nil, err
	}
	c := newCleanCopy(x, dest, groups)
	r = &copyReport{Dest: dest, Cues: c.cues, Problems: []string{}}
	g.stage("Copying and checking")
	ready, err := c.run(ctx, &g.progress, r)
	if err != nil {
		return r, err
	}
	g.stage("Creating the crates")
	folders, err := c.crates(ready)
	if err != nil {
		return r, err
	}
	j, err := destination(filepath.VolumeName(dest), g.initial.out)
	if err != nil {
		return r, err
	}
	if err := locate(folders, j.target); err != nil {
		return r, err
	}
	if j.steps, err = plan(folders, j.target, true); err != nil {
		return r, err
	}
	for _, s := range j.steps {
		if s.data != nil {
			r.Crates++
		}
	}
	if r.Backup, err = j.execute(e); err != nil {
		return r, fmt.Errorf("the music is copied, but not the crates: %w. Start again: the files already copied are kept", err)
	}
	return r, nil
}

func (g *gui) copyStatus(request) (any, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	s := g.copy
	s.Done, s.Total = g.progress.done.Load(), g.progress.total.Load()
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
