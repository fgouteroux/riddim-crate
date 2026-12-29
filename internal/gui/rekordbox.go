package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

const rekordboxName = "riddimcrate-rekordbox.xml"

// rekordboxFolder is the folder of the file that rekordbox imports.
func (g *gui) rekordboxFolder() (string, error) {
	if dir := g.initial.Out; dir != "" { // in test mode
		return dir, os.MkdirAll(dir, 0o755)
	}
	lib, err := g.library()
	return lib.Music, err
}

// exportRekordbox writes the file that rekordbox imports. Serato and the music
// are only read.
func (g *gui) exportRekordbox(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if _, err := g.refreshIndex(req); err != nil {
		return nil, err
	}
	x := g.music
	if req.Kind == "set" {
		return g.exportSet(x, req)
	}
	j, err := job.Destination(disk.Of(x.Source), g.initial.Out)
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
	dir, err := g.rekordboxFolder()
	if err != nil {
		return nil, err
	}
	return g.writeRekordbox(f, res, filepath.Join(dir, rekordboxName), "")
}

// exportSet adds a set to the file, which keeps the playlists it already has:
// rekordbox reads only one file.
func (g *gui) exportSet(x *music.Index, req request) (any, error) {
	if len(req.Tracks) == 0 {
		return nil, errors.New("the set is empty")
	}
	if strings.TrimSpace(req.Name) == "" {
		return nil, errors.New("give the set a name")
	}
	if err := asRead(x, req.Tracks); err != nil {
		return nil, err
	}
	dir, err := g.rekordboxFolder()
	if err != nil {
		return nil, err
	}
	file := filepath.Join(dir, rekordboxName)
	set, res := music.SetFile(x, req.Name, req.Tracks)
	if res.Tracks == 0 {
		return nil, errors.New("there is no track to export")
	}
	f, err := music.ReadRekordboxFile(file)
	if errors.Is(err, os.ErrNotExist) {
		f, err = set, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the file for rekordbox cannot be read, export your crates again to replace it: %w", err)
	}
	name := f.AddSet(set)
	return g.writeRekordbox(f, res, file, name)
}

func (g *gui) writeRekordbox(f music.RekordboxFile, res music.RekordboxResult, file, set string) (any, error) {
	g.exported = file
	e, err := g.log.Begin("export for rekordbox", "file", file)
	if err != nil {
		return nil, err
	}
	err = f.Save(file)
	e.End(err, "playlists", res.Playlists, "tracks", res.Tracks)
	return map[string]any{"file": file, "result": res, "name": set}, err
}

func (g *gui) revealExport(request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	if g.exported == "" {
		return nil, errors.New("nothing was exported yet")
	}
	return struct{}{}, win.ShowInExplorer(g.exported)
}
