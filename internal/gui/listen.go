package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"riddim-crate/internal/music"
)

// Windows does not know all these types, or gives them other names.
var audioTypes = map[string]string{
	".mp3": "audio/mpeg", ".wav": "audio/wav", ".flac": "audio/flac", ".m4a": "audio/mp4",
	".aac": "audio/aac", ".aif": "audio/aiff", ".aiff": "audio/aiff", ".ogg": "audio/ogg",
}

// listen sends the sound of a track to the window. Only the tracks of the
// music that was read can be asked for.
func (g *gui) listen(w http.ResponseWriter, r *http.Request) {
	g.work.Lock()
	x := g.music
	g.work.Unlock()
	var t *music.Track
	if x != nil {
		t = x.ByPath[r.URL.Query().Get("track")]
	}
	if t == nil {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(filepath.VolumeName(x.Source) + `\` + filepath.FromSlash(t.Path))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", audioTypes[strings.ToLower(filepath.Ext(t.Path))])
	http.ServeContent(w, r, "", info.ModTime(), f)
}
