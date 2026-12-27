package main

import (
	"errors"
	"os"
	"path/filepath"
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
	j, err := destination(filepath.VolumeName(x.source), g.initial.out)
	if err != nil {
		return nil, err
	}
	var folders []folder
	switch req.Kind {
	case "crates":
		if folders, err = crateFolders(j.target); errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("there is no Serato crate on this drive")
		}
	case "folders":
		folders, err = scan(x.source, filepath.Base(x.source))
	default:
		err = errors.New("choose what to export")
	}
	if err != nil {
		return nil, err
	}
	f, res := rekordboxFile(x, folders)
	if res.Tracks == 0 {
		return nil, errors.New("there is no track to export")
	}
	dir := g.initial.out // in test mode
	if dir == "" {
		lib, err := g.library()
		if err != nil {
			return nil, err
		}
		dir = lib.backups // the Music folder of Windows
	} else if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	g.exported = filepath.Join(dir, rekordboxName)
	e, err := g.log.begin("export for rekordbox", "file", g.exported)
	if err != nil {
		return nil, err
	}
	err = f.save(g.exported)
	e.end(err, "playlists", res.Playlists, "tracks", res.Tracks)
	return map[string]any{"file": g.exported, "result": res}, err
}

func (g *gui) revealExport(request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.exported == "" {
		return nil, errors.New("nothing was exported yet")
	}
	return struct{}{}, showInExplorer(g.exported)
}
