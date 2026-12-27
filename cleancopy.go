package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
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
)

// cueEntries returns the cue points and loops saved by Serato in a file, and
// their number; marks are those that could be decoded.
func cueEntries(frame []byte) (string, int, []mark) {
	name := []byte("Serato Markers2\x00")
	i := bytes.Index(frame, name)
	if i < 0 || len(frame) < i+len(name)+2 {
		return "", 0, nil
	}
	coded, _, _ := bytes.Cut(frame[i+len(name)+2:], []byte{0})
	coded = bytes.ReplaceAll(bytes.TrimRight(coded, "=\n"), []byte("\n"), nil)
	if len(coded)%4 == 1 { // Serato leaves out the last character
		coded = append(coded, 'A')
	}
	data := make([]byte, base64.RawStdEncoding.DecodedLen(len(coded)))
	n, _ := base64.RawStdEncoding.Decode(data, coded) // what could be decoded is enough
	data = data[:n]
	if len(data) < 2 {
		return "", 0, nil
	}
	data = data[2:]
	var out strings.Builder
	var marks []mark
	count := 0
	for len(data) > 0 {
		kind, rest, ok := bytes.Cut(data, []byte{0})
		if !ok || len(kind) == 0 || len(rest) < 4 {
			break
		}
		size := uint64(binary.BigEndian.Uint32(rest))
		if size > uint64(len(rest)-4) {
			break
		}
		if k := string(kind); k == "CUE" || k == "LOOP" {
			out.WriteString(k)
			out.Write(rest[4 : 4+size])
			count++
			if m, ok := parseMark(k, rest[4:4+size]); ok {
				marks = append(marks, m)
			}
		}
		data = rest[4+size:]
	}
	return out.String(), count, marks
}

// mark is a cue point or a loop. Positions are in milliseconds.
type mark struct {
	loop       bool
	slot       int // from 0
	start, end uint32
	color      [3]byte
	name       string
}

// parseMark decodes an entry, as described in
// https://github.com/Holzhaus/serato-tags/blob/main/docs/serato_markers2.md
func parseMark(kind string, b []byte) (mark, bool) {
	m := mark{loop: kind == "LOOP"}
	color, name := 7, 12
	if m.loop {
		color, name = 15, 20
	}
	if len(b) < name {
		return m, false
	}
	m.slot = int(b[1])
	m.start = binary.BigEndian.Uint32(b[2:])
	if m.loop {
		m.end = binary.BigEndian.Uint32(b[6:])
	}
	copy(m.color[:], b[color:])
	text, _, _ := bytes.Cut(b[name:], []byte{0})
	m.name = strings.ToValidUTF8(string(text), "")
	const unset = 1<<32 - 1
	return m, m.start != unset && (!m.loop || m.end != unset && m.end > m.start)
}

// better reports whether a is a better copy to keep than b: cue points first,
// then beatgrid, BPM and key.
func better(a, b *track) bool {
	if a.cueCount != b.cueCount {
		return a.cueCount > b.cueCount
	}
	if a.grid != b.grid {
		return a.grid
	}
	if (a.bpm > 0) != (b.bpm > 0) {
		return a.bpm > 0
	}
	if (a.key != "") != (b.key != "") {
		return a.key != ""
	}
	return a.path < b.path
}

// cleanCopy copies a music folder with a single file for each recording.
type cleanCopy struct {
	source string // music folder
	dest   string // folder that receives the copy
	music  *index
	keep   map[*track]*track // the copy to keep, for tracks that have copies
	cues   int               // recordings whose copies had different cue points
}

// checkDest checks the destination. sameDrive is only for tests.
func checkDest(source, parent string, sameDrive bool) (string, error) {
	if strings.TrimSpace(parent) == "" {
		return "", errors.New("choose where to copy the music")
	}
	parent, volume, err := checkSource(parent)
	if err != nil {
		return "", err
	}
	if !sameDrive && strings.EqualFold(volume, filepath.VolumeName(source)) {
		return "", fmt.Errorf("choose another drive than %s, where the music already is", volume)
	}
	name := filepath.Base(source)
	if name == `\` {
		name = "Music"
	}
	dest := filepath.Join(parent, name)
	inside := func(a, b string) bool {
		rel, err := filepath.Rel(b, a)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, `..\`)
	}
	if inside(dest, source) || inside(source, dest) {
		return "", errors.New("the copy cannot be inside the music folder, or contain it")
	}
	return dest, nil
}

func newCleanCopy(x *index, dest string, groups [][]*track) *cleanCopy {
	c := &cleanCopy{source: x.source, dest: dest, music: x, keep: map[*track]*track{}}
	for _, g := range groups {
		if len(g) < 2 {
			continue
		}
		best := g[0]
		cues := map[string]bool{}
		for _, t := range g {
			if better(t, best) {
				best = t
			}
			if t.cueCount > 0 {
				cues[t.cues] = true
			}
		}
		if len(cues) > 1 {
			c.cues++
		}
		for _, t := range g {
			c.keep[t] = best
		}
	}
	return c
}

// kept returns the file that stands for a track.
func (c *cleanCopy) kept(t *track) *track {
	if k := c.keep[t]; k != nil {
		return k
	}
	return t
}

// files returns the tracks to copy.
func (c *cleanCopy) files() []*track {
	var out []*track
	for _, t := range c.music.tracks {
		if c.kept(t) == t {
			out = append(out, t)
		}
	}
	return out
}

func (c *cleanCopy) from(t *track) string {
	return filepath.VolumeName(c.source) + `\` + filepath.FromSlash(t.path)
}

func (c *cleanCopy) to(t *track) string {
	rel, err := filepath.Rel(c.source, c.from(t))
	if err != nil { // cannot happen: tracks are inside source
		panic(err)
	}
	return filepath.Join(c.dest, rel)
}

// todo returns the size of what is not there yet, and the number of files.
func (c *cleanCopy) todo() (size int64, files int) {
	for _, t := range c.files() {
		if _, err := os.Stat(c.to(t)); err != nil {
			size += t.size
			files++
		}
	}
	return size, files
}

// identical splits the groups by comparing the whole sound: a fingerprint does
// not notice a copy that is damaged between the parts it reads.
func identical(ctx context.Context, drive string, groups [][]*track, p *progress) ([][]*track, error) {
	var all []*track
	total := int64(0)
	for _, g := range groups {
		for _, t := range g {
			all = append(all, t)
			total += t.audio.size
		}
	}
	p.done.Store(0)
	p.total.Store(total)
	sums := make([]string, len(all))
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(4, runtime.NumCPU()) {
		wg.Go(func() {
			buf := make([]byte, 1<<20)
			for i := range jobs {
				if a := &all[i].audio; ctx.Err() == nil {
					if a.whole == "" {
						a.whole = soundSum(drive+filepath.FromSlash(all[i].path), *a, buf)
					}
					sums[i] = a.whole
				}
				p.done.Add(all[i].audio.size)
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
	var out [][]*track
	i := 0
	for _, g := range groups {
		bySum := map[string][]*track{}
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

func soundSum(file string, a audio, buf []byte) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	parts := []audio{a}
	if strings.EqualFold(filepath.Ext(file), ".m4a") {
		if p := m4aSound(f, a.size); p != nil {
			parts = p
		}
	}
	for _, a := range parts {
		n, err := io.CopyBuffer(h, struct{ io.Reader }{io.NewSectionReader(f, a.start, a.size)}, buf)
		if err != nil || n != a.size {
			return ""
		}
	}
	return string(h.Sum(nil))
}

// copyReport tells what happened during a copy.
type copyReport struct {
	Copied   int      `json:"copied"`
	Already  int      `json:"already"`
	Problems []string `json:"problems"` // files left out, with the reason
	Crates   int      `json:"crates"`
	Cues     int      `json:"cues"`
	Dest     string   `json:"dest"`
	Backup   string   `json:"backup"`
}

// run copies the files, checks them, and returns the tracks that are in place.
// Files already in the destination are never overwritten.
func (c *cleanCopy) run(ctx context.Context, p *progress, r *copyReport) (map[*track]bool, error) {
	files := c.files()
	size, _ := c.todo()
	free, err := freeSpace(c.dest)
	if err != nil {
		return nil, err
	}
	if size+500<<20 > free {
		return nil, fmt.Errorf("not enough space on %s: %.1f GB needed, %.1f GB free", filepath.VolumeName(c.dest),
			float64(size+500<<20)/(1<<30), float64(free)/(1<<30))
	}
	p.done.Store(0)
	p.total.Store(size)
	ready := map[*track]bool{}
	awake := time.Time{}
	for _, t := range files {
		if err := ctx.Err(); err != nil {
			return ready, err
		}
		if time.Since(awake) > 20*time.Second {
			awake = time.Now()
			keepAwake()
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

func (c *cleanCopy) sameSound(t *track, file string, size int64) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	a := audio{size: size}
	if isMP3(file) {
		a = findAudio(f, size)
	}
	if a.size != t.audio.size {
		return false
	}
	x, errX := fingerprint(file, a)
	y, errY := fingerprint(c.from(t), t.audio)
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
func copyChecked(ctx context.Context, from, to string, p *progress) (err error) {
	src, err := os.Open(from)
	if err != nil {
		return &sourceError{from, err}
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return &sourceError{from, err}
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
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
		p.done.Add(int64(n))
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
	sum, err := diskSum(tmp)
	if err != nil {
		return err
	}
	if !bytes.Equal(sum, h.Sum(nil)) {
		return fmt.Errorf("%s was not written correctly: check the drive", to)
	}
	if err := os.Chtimes(tmp, time.Time{}, info.ModTime()); err != nil {
		return err
	}
	return os.Rename(tmp, to)
}

// crates returns the crates of the music folder, with the paths of the copy.
func (c *cleanCopy) crates(ready map[*track]bool) ([]folder, error) {
	folders, err := scan(c.source, filepath.Base(c.dest))
	if err != nil {
		return nil, err
	}
	root := filepath.VolumeName(c.dest) + `\`
	for i, f := range folders {
		seen := map[*track]bool{}
		var paths []string
		for _, p := range f.tracks {
			t := c.music.byPath[p]
			if t == nil { // added since the copy started
				continue
			}
			if t = c.kept(t); ready[t] && !seen[t] {
				seen[t] = true
				paths = append(paths, filepath.ToSlash(strings.TrimPrefix(c.to(t), root)))
			}
		}
		sort.Slice(paths, func(i, j int) bool { return strings.ToLower(paths[i]) < strings.ToLower(paths[j]) })
		folders[i].tracks = paths
	}
	return folders, nil
}
