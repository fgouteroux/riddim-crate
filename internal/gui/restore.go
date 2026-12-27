package gui

import (
	"errors"
	"fmt"
)

func (g *gui) backups(request) (any, error) {
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	list, err := l.SavedBackups()
	return map[string]any{"backups": list, "folder": l.Backups}, err
}

func (g *gui) restore(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.initial.Out != "" {
		return nil, errors.New("restoring is not possible in test mode")
	}
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	list, err := l.SavedBackups()
	if err != nil {
		return nil, err
	}
	for _, b := range list {
		if b.Name != req.Backup {
			continue
		}
		if err := g.checkClosed(); err != nil {
			return nil, err
		}
		e, err := g.log.Begin("restore a backup", "backup", b.Dir, "into", b.Serato)
		if err != nil {
			return nil, err
		}
		safety, err := l.Restore(b)
		e.End(err, "state before", safety)
		if err != nil {
			if safety != "" {
				err = fmt.Errorf("%w (state before the restore: %s)", err, safety)
			}
			return nil, err
		}
		return map[string]any{"crates": b.Crates, "backup": safety}, nil
	}
	return nil, errors.New("backup not found")
}
