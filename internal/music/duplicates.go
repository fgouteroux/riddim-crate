package music

import (
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"riddim-crate/internal/serato"
)

// duplicates is the result of a search for duplicates. Nothing is deleted.
type duplicates struct {
	Same    [][]*Track // same recording
	Title   [][]*Track // same artist and title, other recording
	Folders []folderPair
	Wasted  int64 // size of the extra copies
}

// folderPair is two folders that share most of their recordings.
type folderPair struct {
	A, B           string
	Shared         int
	TotalA, TotalB int
}

func (x *Index) Duplicates(p *Progress) duplicates {
	drive := filepath.VolumeName(x.Source) + string(filepath.Separator)
	bySize := map[int64][]*Track{}
	for _, t := range x.Tracks {
		if t.Audio.size >= minAudio {
			bySize[t.Audio.size] = append(bySize[t.Audio.size], t)
		}
	}
	var todo []*Track
	for _, group := range bySize {
		if len(group) < 2 {
			continue
		}
		for _, t := range group {
			if t.Audio.print == "" {
				todo = append(todo, t)
			}
		}
	}
	p.Done.Store(0)
	p.Total.Store(int64(len(todo)))
	jobs := make(chan *Track)
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for t := range jobs {
				if s, err := fingerprint(drive+filepath.FromSlash(t.Path), t.Audio); err == nil {
					t.Audio.print = s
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

	var d duplicates
	byPrint, bySong := map[string][]*Track{}, map[string][]*Track{}
	dirSize := map[string]int{}
	for _, t := range x.Tracks {
		dirSize[path.Dir(t.Path)]++
		if t.Audio.print != "" {
			byPrint[t.Audio.print] = append(byPrint[t.Audio.print], t)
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
		d.Same = append(d.Same, group)
		largest := int64(0)
		seen := map[string]bool{}
		var dirs []string
		for _, t := range group {
			d.Wasted += t.Size
			largest = max(largest, t.Size)
			if dir := path.Dir(t.Path); !seen[dir] {
				seen[dir] = true
				dirs = append(dirs, dir)
			}
		}
		d.Wasted -= largest
		sort.Strings(dirs)
		for i, a := range dirs {
			for _, b := range dirs[i+1:] {
				shared[[2]string{a, b}]++
			}
		}
	}
	for _, group := range bySong {
		seen := map[string]bool{}
		var out []*Track
		for _, t := range group { // one track for each recording
			if t.Audio.print != "" {
				if seen[t.Audio.print] {
					continue
				}
				seen[t.Audio.print] = true
			}
			out = append(out, t)
		}
		if len(out) > 1 {
			d.Title = append(d.Title, out)
		}
	}
	for pair, n := range shared {
		if a, b := dirSize[pair[0]], dirSize[pair[1]]; n >= 3 && n*10 >= min(a, b)*8 {
			d.Folders = append(d.Folders, folderPair{pair[0], pair[1], n, a, b})
		}
	}
	for _, list := range [][][]*Track{d.Same, d.Title} {
		sort.Slice(list, func(i, j int) bool {
			a, b := list[i][0], list[j][0]
			if a.search != b.search {
				return a.search < b.search
			}
			return a.Path < b.Path
		})
	}
	sort.Slice(d.Folders, func(i, j int) bool {
		a, b := d.Folders[i], d.Folders[j]
		if a.Shared != b.Shared {
			return a.Shared > b.Shared
		}
		return a.A+a.B < b.A+b.B
	})
	return d
}

// songKey identifies a song by its artist and title, or returns "" if one of
// them is missing: titles such as "Track 01" say nothing alone.
func songKey(t *Track) string {
	clean := func(s string) string {
		return strings.TrimSpace(notLetters.ReplaceAllString(serato.PathKey(s), " "))
	}
	artist, title := clean(t.Artist), clean(t.Title)
	if artist == "" || title == "" {
		return ""
	}
	return artist + "\x00" + title
}

const duplicateCrate = "Auto - Duplicates"

func (d duplicates) Crates() []serato.Folder {
	lists := []serato.Folder{{Crate: duplicateCrate}, {Crate: duplicateCrate + "%%Same recording"}, {Crate: duplicateCrate + "%%Same title"}}
	seen := map[*Track]bool{}
	for i, groups := range [][][]*Track{d.Same, d.Title} {
		for _, group := range groups {
			for _, t := range group {
				lists[i+1].Tracks = append(lists[i+1].Tracks, t.Path)
				if !seen[t] {
					seen[t] = true
					lists[0].Tracks = append(lists[0].Tracks, t.Path)
				}
			}
		}
	}
	return lists
}
