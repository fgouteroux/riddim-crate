package gui

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

func (g *gui) backups(request) (any, error) {
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	list, err := l.SavedBackups()
	return map[string]any{"backups": list, "folder": l.Backups, "there": job.Exists(l.Backups), "elsewhere": l.Elsewhere(), "usual": serato.PathKey(l.Backups) == serato.PathKey(l.Music)}, err
}

// revealBackups shows the latest backup in the Windows Explorer, among the
// others, or the folder where they go if there is none.
func (g *gui) revealBackups(request) (any, error) {
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	list, err := l.SavedBackups()
	if err != nil {
		return nil, err
	}
	show := l.Backups
	if len(list) > 0 && filepath.Dir(list[0].Dir) == l.Backups {
		show = list[0].Dir
	}
	return struct{}{}, win.ShowInExplorer(show)
}

// backupNow backs up the library when the user asks for it. Serato must be
// closed, as its database could change during the copy.
func (g *gui) backupNow(request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.initial.Out != "" {
		return nil, errors.New("backing up is not possible in test mode")
	}
	l, err := g.library()
	if err != nil {
		return nil, err
	}
	if err := g.checkClosed(); err != nil {
		return nil, err
	}
	e, err := g.log.Begin("back up the library")
	if err != nil {
		return nil, err
	}
	dir, err := l.Backup()
	e.End(err, "backup", dir)
	return map[string]any{"backup": dir}, err
}

// removeBackup moves a backup to the Recycle Bin.
func (g *gui) removeBackup(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.recycle == nil {
		return nil, errors.New("files cannot be removed in test mode")
	}
	b, err := g.saved(req.Backup)
	if err != nil {
		return nil, err
	}
	size := int64(0)
	if err := filepath.WalkDir(b.Dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		info, err := d.Info()
		if err == nil {
			size += info.Size()
		}
		return err
	}); err != nil {
		return nil, err
	}
	// Windows deletes the oldest files of a full Recycle Bin for good
	room, err := g.binRoom(disk.Of(b.Dir))
	if err != nil {
		return nil, err
	}
	if size > room {
		return nil, errors.New("there is not enough room for this backup in the Recycle Bin: empty it first")
	}
	e, err := g.log.Begin("remove a backup", "backup", b.Dir)
	if err != nil {
		return nil, err
	}
	if err = g.recycle(b.Dir); err != nil {
		e.Add("NOT REMOVED", "file", b.Dir, "reason", music.ErrText(err))
	} else {
		e.Add("REMOVED to the Recycle Bin", "file", b.Dir, "bytes", size)
	}
	e.End(err)
	return map[string]any{"size": size}, err
}

// saved finds a backup by its folder.
func (g *gui) saved(dir string) (serato.Saved, error) {
	l, err := g.library()
	if err != nil {
		return serato.Saved{}, err
	}
	list, err := l.SavedBackups()
	if err != nil {
		return serato.Saved{}, err
	}
	for _, b := range list {
		if b.Dir == dir {
			return b, nil
		}
	}
	return serato.Saved{}, errors.New("backup not found")
}

// backupCrates lists what a backup holds, and what changed since.
func (g *gui) backupCrates(req request) (any, error) {
	b, err := g.saved(req.Backup)
	if err != nil {
		return nil, err
	}
	crates, compared, err := b.Contents()
	return map[string]any{"crates": crates, "compared": compared}, err
}

func (g *gui) backupTracks(req request) (any, error) {
	b, err := g.saved(req.Backup)
	if err != nil {
		return nil, err
	}
	tracks, err := b.Tracks(req.Crate)
	return map[string]any{"tracks": tracks}, err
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
		if b.Dir != req.Backup {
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
