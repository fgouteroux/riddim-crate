package disk

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// A Mac can give an accent in two pieces. Serato writes it in one, in the whole
// path, and the file must still open.
func TestAccents(t *testing.T) {
	for _, name := range []string{"Café/song.mp3", "Songs/Été.mp3", "Ñandú/강남.mp3", "❌ don’t – x.mp3"} {
		file := filepath.Join(t.TempDir(), norm.NFD.String(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		d := Of(file)
		track := Track(d, file)
		if track != norm.NFC.String(track) || filepath.Base(track) != filepath.Base(name) {
			t.Errorf("%q", track)
		}
		if _, err := os.Stat(File(d, track)); err != nil {
			t.Error(err)
		}
	}
}
