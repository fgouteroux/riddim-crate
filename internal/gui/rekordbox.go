package gui

import (
	"errors"
	"os"
	"path/filepath"

	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

const rekordboxName = "riddimcrate-rekordbox.xml"

// exportRekordbox writes the file that rekordbox imports. Serato and the music
// are only read.
func (g *gui) exportRekordbox(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	x := g.music
	j, err := job.Destination(filepath.VolumeName(x.Source), g.initial.Out)
	if err != nil {
		return nil, err
	}
	var folders []serato.Folder
	switch req.Kind {
	case "crates":
		if folders, err = serato.CrateFolders(j.Target); errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("there is no Serato crate on this drive")
		}
	case "folders":
		folders, err = serato.Scan(x.Source, filepath.Base(x.Source))
	default:
		err = errors.New("choose what to export")
	}
	if err != nil {
		return nil, err
	}
	f, res := music.NewRekordboxFile(x, folders)
	if res.Tracks == 0 {
		return nil, errors.New("there is no track to export")
	}
	dir := g.initial.Out // in test mode
	if dir == "" {
		lib, err := g.library()
		if err != nil {
			return nil, err
		}
		dir = lib.Backups // the Music folder of Windows
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	g.exported = filepath.Join(dir, rekordboxName)
	e, err := g.log.Begin("export for rekordbox", "file", g.exported)
	if err != nil {
		return nil, err
	}
	err = f.Save(g.exported)
	e.End(err, "playlists", res.Playlists, "tracks", res.Tracks)
	return map[string]any{"file": g.exported, "result": res}, err
}

func (g *gui) revealExport(request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.exported == "" {
		return nil, errors.New("nothing was exported yet")
	}
	return struct{}{}, win.ShowInExplorer(g.exported)
}
