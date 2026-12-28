package music

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

// Better reports whether a is a better copy to keep than b: cue points first,
// then beatgrid, BPM and key.
func Better(a, b *Track) bool {
	if a.CueCount != b.CueCount {
		return a.CueCount > b.CueCount
	}
	if a.grid != b.grid {
		return a.grid
	}
	if (a.BPM > 0) != (b.BPM > 0) {
		return a.BPM > 0
	}
	if (a.Key != "") != (b.Key != "") {
		return a.Key != ""
	}
	return a.Path < b.Path
}

// cleanCopy copies a music folder with a single file for each recording.
type cleanCopy struct {
	source string // music folder
	dest   string // folder that receives the copy
	music  *Index
	keep   map[*Track]*Track // the copy to keep, for tracks that have copies
	Cues   int               // recordings whose copies had different cue points
}

// CheckDest checks the destination. sameDrive is only for tests.
func CheckDest(source, parent string, sameDrive bool) (string, error) {
	if strings.TrimSpace(parent) == "" {
		return "", errors.New("choose where to copy the music")
	}
	parent, volume, err := win.CheckSource(parent)
	if err != nil {
		return "", err
	}
	if !sameDrive && disk.Same(parent, source) {
		return "", fmt.Errorf("choose another drive than %s, where the music already is", volume)
	}
	name := filepath.Base(source)
	if name == string(filepath.Separator) { // a whole drive
		name = "Music"
	}
	dest := filepath.Join(parent, name)
	inside := func(a, b string) bool {
		rel, err := filepath.Rel(b, a)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if inside(dest, source) || inside(source, dest) {
		return "", errors.New("the copy cannot be inside the music folder, or contain it")
	}
	return dest, nil
}

func NewCleanCopy(x *Index, dest string, groups [][]*Track) *cleanCopy {
	c := &cleanCopy{source: x.Source, dest: dest, music: x, keep: map[*Track]*Track{}}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		best := g[0]
		cues := map[string]bool{}
		for _, t := range g {
			if Better(t, best) {
				best = t
			}
			if t.CueCount > 0 {
				cues[t.cues] = true
			}
		}
		if len(cues) > 1 {
			c.Cues++
		}
		for _, t := range g {
			c.keep[t] = best
		}
	}
	return c
}

// kept returns the file that stands for a track.
func (c *cleanCopy) kept(t *Track) *Track {
	if k := c.keep[t]; k != nil {
		return k
	}
	return t
}

// Files returns the tracks to copy.
func (c *cleanCopy) Files() []*Track {
	var out []*Track
	for _, t := range c.music.Tracks {
		if c.kept(t) == t {
			out = append(out, t)
		}
	}
	return out
}

func (c *cleanCopy) from(t *Track) string {
	return c.music.File(t.Path)
}

func (c *cleanCopy) to(t *Track) string {
	rel := t.Path
	if root := c.music.Root(); root != "." { // tracks are inside source
		rel = strings.TrimPrefix(rel, root+"/")
	}
	return filepath.Join(c.dest, filepath.FromSlash(rel))
}

// Todo returns the size of what is not there yet, and the number of files.
func (c *cleanCopy) Todo() (size int64, files int) {
	for _, t := range c.Files() {
		if _, err := os.Stat(c.to(t)); err != nil {
			size += t.Size
			files++
		}
	}
	return size, files
}

// Identical splits the groups by comparing the whole sound: a fingerprint does
// not notice a copy that is damaged between the parts it reads.
func (x *Index) Identical(ctx context.Context, groups [][]*Track, p *Progress) ([][]*Track, error) {
	var all []*Track
	total := int64(0)
	for _, g := range groups {
		for _, t := range g {
			all = append(all, t)
			total += t.Audio.size
		}
	}
	p.Done.Store(0)
	p.Total.Store(total)
	sums := make([]string, len(all))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(4, runtime.NumCPU()) {
		wg.Go(func() {
			buf := make([]byte, 1<<20)
			for i := range jobs {
				if a := &all[i].Audio; ctx.Err() == nil {
					if a.Whole == "" {
						a.Whole = soundSum(x.File(all[i].Path), *a, buf)
					}
					sums[i] = a.Whole
				}
				p.Done.Add(all[i].Audio.size)
			}
		})
	}
	for i := range all {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	var out [][]*Track
	i := 0
	for _, g := range groups {
		bySum := map[string][]*Track{}
		var order []string
		for _, t := range g {
			if s := sums[i]; s != "" { // an unreadable file stands alone
				if bySum[s] == nil {
					order = append(order, s)
				}
				bySum[s] = append(bySum[s], t)
			}
			i++
		}
		for _, s := range order {
			if len(bySum[s]) > 1 {
				out = append(out, bySum[s])
			}
		}
	}
	return out, nil
}

// CopyReport tells what happened during a copy.
type CopyReport struct {
	Copied   int      `json:"copied"`
	Already  int      `json:"already"`
	Problems []string `json:"problems"` // files left out, with the reason
	Crates   int      `json:"crates"`
	Cues     int      `json:"cues"`
	Dest     string   `json:"dest"`
	Backup   string   `json:"backup"`
}

// Run copies the files, checks them, and returns the tracks that are in place.
// Files already in the destination are never overwritten.
func (c *cleanCopy) Run(ctx context.Context, p *Progress, r *CopyReport) (map[*Track]bool, error) {
	files := c.Files()
	size, _ := c.Todo()
	free, err := win.FreeSpace(c.dest)
	if err != nil {
		return nil, err
	}
	if size+500<<20 > free {
		return nil, fmt.Errorf("not enough space on %s: %.1f GB needed, %.1f GB free", disk.Of(c.dest),
			float64(size+500<<20)/(1<<30), float64(free)/(1<<30))
	}
	p.Done.Store(0)
	p.Total.Store(size)
	ready := map[*Track]bool{}
	awake := time.Time{}
	for _, t := range files {
		if err := ctx.Err(); err != nil {
			return ready, err
		}
		if time.Since(awake) > 20*time.Second {
			awake = time.Now()
			win.KeepAwake()
		}
		to := c.to(t)
		if info, err := os.Stat(to); err == nil {
			// Serato may have changed its tags: only the sound must be the same
			if info.Mode().IsRegular() && c.sameSound(t, to, info.Size()) {
				ready[t] = true
				r.Already++
			} else {
				r.Problems = append(r.Problems, fmt.Sprintf("%s: another file is already there", to))
			}
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return ready, err
		}
		err := copyChecked(ctx, c.from(t), to, p)
		var source *sourceError
		switch {
		case err == nil:
			ready[t] = true
			r.Copied++
		case errors.As(err, &source):
			r.Problems = append(r.Problems, source.Error())
		default: // the destination is full, disconnected...
			return ready, err
		}
	}
	return ready, nil
}

func (c *cleanCopy) sameSound(t *Track, file string, size int64) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	a := audio{size: size}
	if isMP3(file) {
		a = findAudio(f, size)
	}
	if a.size != t.Audio.size {
		return false
	}
	x, errX := fingerprint(file, a)
	y, errY := fingerprint(c.from(t), t.Audio)
	return errX == nil && errY == nil && x == y
}

// sourceError is a problem with one music file, not with the destination.
type sourceError struct {
	file string
	err  error
}

func (e *sourceError) Error() string { return e.file + ": " + e.err.Error() }

// copyChecked copies a file under a temporary name, reads it again from the
// disk, and gives it its name only if it is identical.
func copyChecked(ctx context.Context, from, to string, p *Progress) (err error) {
	src, err := os.Open(from)
	if err != nil {
		return &sourceError{from, err}
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return &sourceError{from, err}
	}
	if err := disk.MakeFolder(filepath.Dir(to)); err != nil {
		return err
	}
	tmp := to + ".part"
	dst, err := os.Create(tmp)
	if err != nil {
		return err
	}
	defer func() {
		dst.Close()
		if err != nil {
			os.Remove(tmp)
		}
	}()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		n, rerr := src.Read(buf)
		h.Write(buf[:n])
		if _, err := dst.Write(buf[:n]); err != nil {
			return err
		}
		p.Done.Add(int64(n))
		if rerr == io.EOF {
			break
		} else if rerr != nil {
			return &sourceError{from, rerr}
		}
	}
	if err := dst.Sync(); err != nil {
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	sum, err := win.DiskSum(tmp)
	if err != nil {
		return err
	}
	if !bytes.Equal(sum, h.Sum(nil)) {
		return fmt.Errorf("%s was not written correctly: check the drive", to)
	}
	if err := os.Chtimes(tmp, time.Time{}, info.ModTime()); err != nil {
		return err
	}
	if err := os.Rename(tmp, to); err != nil {
		return err
	}
	disk.DropMark(to)
	return nil
}

// Crates returns the crates of the music folder, with the paths of the copy.
func (c *cleanCopy) Crates(ready map[*Track]bool) ([]serato.Folder, error) {
	folders, err := serato.Scan(c.source, filepath.Base(c.dest))
	if err != nil {
		return nil, err
	}
	drive := disk.Of(c.dest)
	for i, f := range folders {
		seen := map[*Track]bool{}
		var paths []string
		for _, p := range f.Tracks {
			t := c.music.Track(p)
			if t == nil { // added since the copy started
				continue
			}
			if t = c.kept(t); ready[t] && !seen[t] {
				seen[t] = true
				paths = append(paths, disk.Track(drive, c.to(t)))
			}
		}
		sort.Slice(paths, func(i, j int) bool { return strings.ToLower(paths[i]) < strings.ToLower(paths[j]) })
		folders[i].Tracks = paths
	}
	return folders, nil
}
