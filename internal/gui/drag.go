package gui

import (
	"errors"
	"path/filepath"

	"riddim-crate/internal/win"
)

// drag gives a track to the program where it is dropped. It answers when the
// button of the mouse is released.
func (g *gui) drag(req request) (any, error) {
	g.work.Lock()
	x, t, err := g.ready(req)
	g.work.Unlock() // the drag can be long
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, errors.New("choose a track first")
	}
	done, err := win.DragFile(filepath.VolumeName(x.Source) + `\` + filepath.FromSlash(t.Path))
	return map[string]bool{"dropped": done}, err
}
