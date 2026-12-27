package main

import (
	"context"
	"errors"
	"path/filepath"
)

// reviewCopies compares the whole sound of all the copies. It returns those that
// can be removed, with one file left for each sound, and the files of the
// recordings whose sound is not the same everywhere.
func (g *gui) reviewCopies(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	// stopped by the button, or when the window closes
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	g.mu.Lock()
	g.cancelCopy = cancel
	g.mu.Unlock()
	d := x.duplicates(&g.progress)
	groups, err := identical(ctx, filepath.VolumeName(x.source)+`\`, d.same, &g.progress)
	if errors.Is(err, context.Canceled) {
		return nil, errors.New("review stopped. What was compared is kept: start again to continue")
	} else if err != nil {
		return nil, err
	}

	extra, differ := []string{}, []string{}
	alike := map[*track]int{} // number of files with the same sound
	for _, group := range groups {
		best := group[0]
		for _, t := range group {
			alike[t] = len(group)
			if better(t, best) {
				best = t
			}
		}
		for _, t := range group {
			if t != best {
				extra = append(extra, t.path)
			}
		}
	}
	for _, group := range d.same {
		if alike[group[0]] != len(group) {
			for _, t := range group {
				differ = append(differ, t.path)
			}
		}
	}
	return map[string]any{"extra": extra, "differ": differ}, nil
}

// room returns how much the Recycle Bin of the music can still take.
func (g *gui) room(req request) (any, error) {
	if g.binRoom == nil {
		return nil, errors.New("files cannot be removed in test mode")
	}
	_, volume, err := checkSource(req.Source)
	if err != nil {
		return nil, err
	}
	n, err := g.binRoom(volume)
	return map[string]any{"room": n}, err
}
