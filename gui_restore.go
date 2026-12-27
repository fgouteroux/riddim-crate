package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// localLibrary returns the library of this computer.
func localLibrary() (library, error) {
	return findLibrary(filepath.VolumeName(os.Getenv("LOCALAPPDATA")))
}

func (g *gui) backups(request) (any, error) {
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	list, err := l.savedBackups()
	return map[string]any{"backups": list, "folder": l.backups}, err
}

func (g *gui) restore(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.initial.out != "" {
		return nil, errors.New("restoring is not possible in test mode")
	}
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	list, err := l.savedBackups()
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
		e, err := g.log.begin("restore a backup", "backup", b.dir, "into", b.Serato)
		if err != nil {
			return nil, err
		}
		safety, err := l.restore(b)
		e.end(err, "state before", safety)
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
