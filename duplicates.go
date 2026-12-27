package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
)

// audio is the part of a file that holds the sound, without the tags: two
// copies of a recording keep the same sound when their tags are edited.
type audio struct {
	start, size int64
	print       string // fingerprint, computed only when needed
	whole       string // sum of the whole sound, computed only when needed
}

// findAudio locates the sound of an MP3.
func findAudio(r io.ReaderAt, size int64) audio {
	a := audio{size: size}
	head := make([]byte, 10)
	if _, err := r.ReadAt(head, 0); err == nil && string(head[:3]) == "ID3" {
		a.start = min(size, int64(10+syncsafe(head[6:10])))
	}
	end := size
	tail := make([]byte, 3)
	if size-a.start >= 128 {
		if _, err := r.ReadAt(tail, size-128); err == nil && string(tail) == "TAG" {
			end -= 128
		}
	}
	a.size = end - a.start
	return a
}

const (
	blockSize = 64 << 10
	minAudio  = 16 << 10 // shorter files are broken, or not music
)

// fingerprint reads the beginning, the middle and the end of the sound. With
// the same length too, it is the same recording, but a copy damaged elsewhere
// is not noticed.
func fingerprint(file string, a audio) (string, error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	fmt.Fprintln(h, a.size)
	n := min(a.size, blockSize)
	for _, at := range []int64{0, (a.size - n) / 2, a.size - n} {
		if _, err := io.Copy(h, io.NewSectionReader(f, a.start+at, n)); err != nil {
			return "", err
		}
	}
	return string(h.Sum(nil)), nil
}

// duplicates is the result of a search for duplicates. Nothing is deleted.
type duplicates struct {
	same    [][]*track // same recording
	title   [][]*track // same artist and title, other recording
	folders []folderPair
	wasted  int64 // size of the extra copies
}

// folderPair is two folders that share most of their recordings.
type folderPair struct {
	a, b           string
	shared         int
	totalA, totalB int
}

func (x *index) duplicates(p *progress) duplicates {
	drive := filepath.VolumeName(x.source) + string(filepath.Separator)
	bySize := map[int64][]*track{}
	for _, t := range x.tracks {
		if t.audio.size >= minAudio {
			bySize[t.audio.size] = append(bySize[t.audio.size], t)
		}
	}
	var todo []*track
	for _, group := range bySize {
		if len(group) < 2 {
			continue
		}
		for _, t := range group {
			if t.audio.print == "" {
				todo = append(todo, t)
			}
		}
	}
	p.done.Store(0)
	p.total.Store(int64(len(todo)))
	jobs := make(chan *track)
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for t := range jobs {
				if s, err := fingerprint(drive+filepath.FromSlash(t.path), t.audio); err == nil {
					t.audio.print = s
				}
				p.done.Add(1)
			}
		})
	}
	for _, t := range todo {
		jobs <- t
	}
	close(jobs)
	wg.Wait()

	var d duplicates
	byPrint, bySong := map[string][]*track{}, map[string][]*track{}
	dirSize := map[string]int{}
	for _, t := range x.tracks {
		dirSize[path.Dir(t.path)]++
		if t.audio.print != "" {
			byPrint[t.audio.print] = append(byPrint[t.audio.print], t)
		}
		if s := songKey(t); s != "" {
			bySong[s] = append(bySong[s], t)
		}
	}
	shared := map[[2]string]int{}
	for _, group := range byPrint {
		if len(group) < 2 {
			continue
		}
		d.same = append(d.same, group)
		largest := int64(0)
		seen := map[string]bool{}
		var dirs []string
		for _, t := range group {
			d.wasted += t.size
			largest = max(largest, t.size)
			if dir := path.Dir(t.path); !seen[dir] {
				seen[dir] = true
				dirs = append(dirs, dir)
			}
		}
		d.wasted -= largest
		sort.Strings(dirs)
		for i, a := range dirs {
			for _, b := range dirs[i+1:] {
				shared[[2]string{a, b}]++
			}
		}
	}
	for _, group := range bySong {
		seen := map[string]bool{}
		var out []*track
		for _, t := range group { // one track for each recording
			if t.audio.print != "" {
				if seen[t.audio.print] {
					continue
				}
				seen[t.audio.print] = true
			}
			out = append(out, t)
		}
		if len(out) > 1 {
			d.title = append(d.title, out)
		}
	}
	for pair, n := range shared {
		if a, b := dirSize[pair[0]], dirSize[pair[1]]; n >= 3 && n*10 >= min(a, b)*8 {
			d.folders = append(d.folders, folderPair{pair[0], pair[1], n, a, b})
		}
	}
	for _, list := range [][][]*track{d.same, d.title} {
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i][0], list[j][0]
			if a.search != b.search {
				return a.search < b.search
			}
			return a.path < b.path
		})
	}
	sort.Slice(d.folders, func(i, j int) bool {
		a, b := d.folders[i], d.folders[j]
		if a.shared != b.shared {
			return a.shared > b.shared
		}
		return a.a+a.b < b.a+b.b
	})
	return d
}

// songKey identifies a song by its artist and title, or returns "" if one of
// them is missing: titles such as "Track 01" say nothing alone.
func songKey(t *track) string {
	clean := func(s string) string {
		return strings.TrimSpace(notLetters.ReplaceAllString(pathKey(s), " "))
	}
	artist, title := clean(t.artist), clean(t.title)
	if artist == "" || title == "" {
		return ""
	}
	return artist + "\x00" + title
}

const duplicateCrate = "Auto - Duplicates"

func (d duplicates) crates() []folder {
	lists := []folder{{crate: duplicateCrate}, {crate: duplicateCrate + "%%Same recording"}, {crate: duplicateCrate + "%%Same title"}}
	seen := map[*track]bool{}
	for i, groups := range [][][]*track{d.same, d.title} {
		for _, group := range groups {
			for _, t := range group {
				lists[i+1].tracks = append(lists[i+1].tracks, t.path)
				if !seen[t] {
					seen[t] = true
					lists[0].tracks = append(lists[0].tracks, t.path)
				}
			}
		}
	}
	return lists
}

// audioOf opens an MP3 once for its tags and its sound.
func audioOf(file string, size int64) (tags, audio, error) {
	f, err := os.Open(file)
	if err != nil {
		return tags{}, audio{}, err
	}
	defer f.Close()
	// most tags fit in the first block, which is then read only once
	head := make([]byte, 16<<10)
	n, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return tags{}, audio{}, err
	}
	r := &headReader{bytes.NewReader(head[:n]), int64(n), f}
	t, err := parseID3(r)
	return t, findAudio(r, size), err
}

// headReader serves the beginning of a file from memory.
type headReader struct {
	head *bytes.Reader
	n    int64
	file io.ReaderAt
}

func (h *headReader) ReadAt(b []byte, at int64) (int, error) {
	if at+int64(len(b)) <= h.n {
		return h.head.ReadAt(b, at)
	}
	return h.file.ReadAt(b, at)
}
