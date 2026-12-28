// Package music reads a music folder and works on its tracks: matches, sets,
// duplicates, problems, clean copy and export for rekordbox.
package music

import (
	"cmp"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/serato"
)

// Track is one audio file of the music folder.
type Track struct {
	tags
	Path   string // from the drive root, with /, as in the crates
	top    string // first folder below the music folder, or ""
	Riddim string // riddim of its folder, or ""
	Read   bool   // the tags could be read
	search string
	Size   int64
	Mod    time.Time
	Audio  audio
	Kbps   int // mean bitrate, or 0 if it is unknown

	Version string  // remix, intro…, or "" for an original song
	Words   string  // clean, raw, or "" if unknown
	noTitle bool    // title comes from the file name
	Checked bool    // sound was checked
	Sound   problem // result of that check
}

// Index is the content of a music folder.
type Index struct {
	Source string
	Tracks []*Track
	ByPath map[string]*Track // for a path from elsewhere, use Track
}

type Progress struct{ Done, Total atomic.Int64 }

// BuildIndex reads the tags of all tracks. Files that did not change since old
// are not read again.
func BuildIndex(source string, old *Index, p *Progress) (*Index, error) {
	idx := &Index{Source: source, ByPath: map[string]*Track{}}
	drive := disk.Of(source)
	var todo []*Track
	err := filepath.WalkDir(source, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() && file != source && disk.CannotOpen(err) {
				return fmt.Errorf("macOS cannot open this folder because of the way its accents are written: rename it on Windows. %s", file)
			}
			return err
		}
		if d.IsDir() {
			if d.Name() == "_Serato_" || disk.Extra(d.Name()) {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !serato.IsAudio(d.Name()) {
			return nil
		}
		info, err := infoOf(d)
		if disk.CannotOpen(err) {
			t := &Track{Path: disk.Track(drive, file), Checked: true, Sound: problem{"broken", "macOS cannot open it because of the way its accents are written: rename it on Windows"}}
			idx.Tracks = append(idx.Tracks, t)
			idx.ByPath[t.Path] = t
			return nil
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, file)
		if err != nil {
			return err
		}
		t := &Track{Path: disk.Track(drive, file), Size: info.Size(), Mod: info.ModTime(), Audio: audio{size: info.Size()}}
		dir := path.Dir(disk.Composed(filepath.ToSlash(rel)))
		if dir != "." {
			t.top, _, _ = strings.Cut(dir, "/")
		}
		t.Riddim = riddimOf(path.Join(disk.Composed(filepath.Base(source)), dir))
		if old != nil {
			if o := old.ByPath[t.Path]; o != nil && o.Size == t.Size && o.Mod.Equal(t.Mod) {
				t.tags, t.Audio, t.Read, t.Kbps = o.tags, o.Audio, o.Read, o.Kbps
				t.noTitle, t.Checked, t.Sound = o.noTitle, o.Checked, o.Sound
			}
		}
		if !t.Read && isMP3(file) || t.Kbps == 0 && isM4A(file) {
			todo = append(todo, t)
		}
		idx.Tracks = append(idx.Tracks, t)
		idx.ByPath[t.Path] = t
		return nil
	})
	if err != nil {
		return nil, err
	}

	p.Done.Store(0)
	p.Total.Store(int64(len(todo)))
	jobs := make(chan *Track)
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for t := range jobs {
				file := disk.File(drive, t.Path)
				if isM4A(file) {
					if f, err := os.Open(file); err == nil {
						_, t.Kbps = M4aLength(f, t.Size)
						f.Close()
					}
				} else if tg, a, kbps, err := audioOf(file, t.Size); err == nil {
					t.tags, t.Audio, t.Kbps, t.Read = tg, a, kbps, true
				}
				p.Done.Add(1)
			}
		})
	}
	for _, t := range todo {
		jobs <- t
	}
	close(jobs)
	wg.Wait()

	for _, t := range idx.Tracks {
		if t.Title == "" {
			t.noTitle = true
			t.Title = strings.TrimSuffix(path.Base(t.Path), path.Ext(t.Path))
		}
		t.Version, t.Words = versionOf(t), wordsOf(t)
		t.search = serato.PathKey(t.Artist + " " + t.Title + " " + path.Base(t.Path) + " " + t.Riddim)
	}
	return idx, nil
}

var (
	riddimWord = regexp.MustCompile(`(?i)\bridd?im\b`)
	severalOf  = regexp.MustCompile(`(?i)\b(singles?|riddim[sz]|collections?)\b`)
	inBrackets = regexp.MustCompile(`\([^)]*\)|\[[^\]]*\]`)
	notLetters = regexp.MustCompile(`[^\p{L}\p{N}]+`)
	seriesName = regexp.MustCompile(`(?i)^\s*riddim driven\b`)
	leadingBPM = regexp.MustCompile(`^(\d+ )+`)
)

// riddimOf finds the riddim name in the deepest folder that names one:
// "93 PEPPERSEED RIDDIM (1994)" gives "pepperseed".
func riddimOf(dir string) string {
	parts := strings.Split(dir, "/")
	for i := len(parts) - 1; i >= 0; i-- {
		name := inBrackets.ReplaceAllString(strings.ReplaceAll(parts[i], "_", " "), " ")
		name = seriesName.ReplaceAllString(name, "")
		at := riddimWord.FindStringIndex(name)
		if at == nil || severalOf.MatchString(name) {
			continue
		}
		clean := strings.TrimSpace(notLetters.ReplaceAllString(strings.ToLower(name[:at[0]]), " "))
		if short := leadingBPM.ReplaceAllString(clean+" ", ""); short != "" {
			clean = strings.TrimSpace(short)
		}
		if clean != "" {
			return clean
		}
	}
	return ""
}

// find returns the tracks that contain all the words of the query.
// Find searches in some folders, or everywhere if folders is nil.
func (x *Index) Find(query string, limit int, folders Ticks) []*Track {
	words := strings.Fields(serato.PathKey(query))
	var out []*Track
	if len(words) == 0 {
		return out
	}
next:
	for _, t := range x.Tracks {
		for _, w := range words {
			if !strings.Contains(t.search, w) {
				continue next
			}
		}
		if !folders.allow(t) {
			continue
		}
		if out = append(out, t); len(out) == limit {
			break
		}
	}
	return out
}

// infoOf can be replaced by the tests.
var infoOf = fs.DirEntry.Info

// Track finds a track by its path, which can come from a crate, the history or
// the window; nil if it is not there.
func (x *Index) Track(p string) *Track { return x.ByPath[disk.Composed(p)] }

// File returns the full path of a track.
func (x *Index) File(track string) string { return disk.File(disk.Of(x.Source), track) }

// Root returns the music folder as it is written in the paths of the tracks.
func (x *Index) Root() string {
	root := strings.TrimSuffix(disk.Track(disk.Of(x.Source), x.Source), "/")
	if root == "" {
		return "." // a whole drive
	}
	return root
}

// Known completes a track of the history with what was read in the music
// folder. The track can also come from elsewhere.
func (x *Index) Known(t *Track) *Track {
	if o := x.Track(t.Path); o != nil {
		if (o.BPM > 0 || t.BPM == 0) && (o.Key != "" || t.Key == "") {
			return o
		}
		c := *o // Serato has analyzed it since then
		if c.BPM == 0 {
			c.BPM = t.BPM
		}
		if c.Key == "" {
			c.Key = t.Key
		}
		return &c
	}
	c := *t
	if c.BPM == 0 || c.Title == "" { // Serato does not always write them
		if f := readTrack(x.File(c.Path), c.Path); f != nil {
			c.Artist, c.Title = cmp.Or(c.Artist, f.Artist), cmp.Or(c.Title, f.Title)
			c.BPM, c.Key = cmp.Or(c.BPM, f.BPM), cmp.Or(c.Key, f.Key)
		}
	}
	if c.Title == "" {
		c.Title = strings.TrimSuffix(path.Base(c.Path), path.Ext(c.Path))
	}
	c.Riddim = riddimOf(path.Dir(c.Path))
	c.Version, c.Words = versionOf(&c), wordsOf(&c)
	return &c
}

func isM4A(file string) bool { return strings.EqualFold(path.Ext(file), ".m4a") }

// readTrack reads a file that is not in the index; nil if it is not there.
func readTrack(file, p string) *Track {
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	t := &Track{Path: p, Size: info.Size()}
	if isMP3(p) {
		if tg, _, kbps, err := audioOf(file, t.Size); err == nil {
			t.tags, t.Kbps = tg, kbps
		}
	}
	if t.Title == "" {
		t.Title = strings.TrimSuffix(path.Base(p), path.Ext(p))
	}
	return t
}
