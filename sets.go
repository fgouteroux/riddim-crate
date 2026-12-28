package main

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf16"

	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

// The commands that find tracks and build a set. They answer in JSON, for
// scripts and assistants.

// isSetCommand reports whether one of these commands is asked.
func isSetCommand(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		if !strings.HasPrefix(a, "-") {
			return false
		}
		name, _, _ := strings.Cut(strings.TrimLeft(a, "-"), "=")
		return name == "find" || name == "folders" || name == "list" || name == "list-riddim" || name == "set" || name == "save-set"
	})
}

type setOptions struct {
	source, out                                  string
	find, in, folders                            []string
	list, listRiddim                             []string
	from                                         int      // first track to list
	set, tracks, prefer                          []string // ids
	name, tempo, lyrics                          string
	without                                      []string
	minutes, each                                float64
	riddim, quality                              int
	another                                      uint64
	dryRun                                       bool
	finding, building, saving, listing, browsing bool
}

// foundTrack is a track in the answers.
type foundTrack struct {
	ID      string  `json:"id"`
	Artist  string  `json:"artist"`
	Title   string  `json:"title"`
	BPM     float64 `json:"bpm"` // 0 if unknown
	Key     string  `json:"key"`
	Riddim  string  `json:"riddim,omitempty"`
	Version string  `json:"version"`
	Lyrics  string  `json:"lyrics,omitempty"`
	Kbps    int     `json:"kbps"`
	Folder  string  `json:"folder"`
	Why     string  `json:"why,omitempty"` // in a set: first, wanted or preferred
}

// trackID is short and has no special character, unlike the path of a file.
func trackID(t *music.Track) string {
	sum := sha256.Sum256([]byte(t.Path))
	return hex.EncodeToString(sum[:5])
}

func shown(x *music.Index, t *music.Track) foundTrack {
	folder := strings.TrimPrefix(strings.TrimPrefix(path.Dir(t.Path), x.Root()), "/")
	return foundTrack{ID: trackID(t), Artist: t.Artist, Title: t.Title, BPM: math.Round(t.BPM*100) / 100, Key: t.Key, Riddim: t.Riddim,
		Version: cmp.Or(t.Version, "original"), Lyrics: t.Words, Kbps: t.Kbps, Folder: folder}
}

func parseSet(args []string) (setOptions, error) {
	o := setOptions{}
	fs := flag.NewFlagSet("RiddimCrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	add := func(to *[]string) func(string) error {
		return func(s string) error { *to = append(*to, s); return nil }
	}
	list := func(to *[]string) func(string) error {
		return func(s string) error {
			*to = append(*to, strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })...)
			return nil
		}
	}
	fs.Func("find", "", add(&o.find))
	fs.Func("folders", "", add(&o.folders))
	fs.Func("list", "", add(&o.list))
	fs.Func("list-riddim", "", add(&o.listRiddim))
	fs.IntVar(&o.from, "from", 1, "")
	fs.Func("in", "", add(&o.in))
	fs.Func("set", "", list(&o.set))
	fs.Func("tracks", "", list(&o.tracks))
	fs.Func("prefer", "", list(&o.prefer))
	fs.Func("without", "", list(&o.without))
	fs.StringVar(&o.name, "save-set", "", "")
	fs.StringVar(&o.out, "out", "", "")
	fs.StringVar(&o.tempo, "tempo", "same", "")
	fs.StringVar(&o.lyrics, "lyrics", "", "")
	fs.Float64Var(&o.minutes, "minutes", 60, "")
	fs.Float64Var(&o.each, "each", 3, "")
	fs.IntVar(&o.riddim, "riddim", 3, "")
	fs.IntVar(&o.quality, "quality", 0, "")
	fs.Uint64Var(&o.another, "another", 0, "")
	fs.BoolVar(&o.dryRun, "dry-run", false, "")
	folders, err := parseAll(fs, args)
	if err != nil {
		return o, err
	}
	fs.Visit(func(f *flag.Flag) {
		o.finding = o.finding || f.Name == "find"
		o.browsing = o.browsing || f.Name == "folders"
		o.listing = o.listing || f.Name == "list" || f.Name == "list-riddim"
		o.building = o.building || f.Name == "set"
		o.saving = o.saving || f.Name == "save-set"
	})
	if len(folders) > 1 {
		return o, fmt.Errorf("one music folder at a time, got %d: %s", len(folders), strings.Join(folders, " | "))
	}
	if len(folders) == 1 {
		o.source = strings.TrimSuffix(folders[0], `"`)
	}
	asked := 0
	for _, on := range []bool{o.finding, o.browsing, o.listing, o.building, o.saving} {
		if on {
			asked++
		}
	}
	switch {
	case asked > 1:
		return o, errors.New("use only one of -find, -folders, -list, -set and -save-set")
	case o.from < 1:
		return o, errors.New("-from starts at 1")
	case o.building && len(o.set) == 0:
		return o, errors.New("-set needs the id of at least one track")
	case o.building && len(o.set) > music.MaxWanted+1:
		return o, fmt.Errorf("-set takes a first track and %d others at most: give the rest to -prefer", music.MaxWanted)
	case o.saving && strings.TrimSpace(o.name) == "":
		return o, errors.New("give the set a name")
	case o.saving && len(o.tracks) == 0:
		return o, errors.New("-save-set needs the ids of the tracks, after -tracks")
	case !slices.Contains([]string{"same", "up", "down"}, o.tempo):
		return o, errors.New("-tempo is same, up or down")
	case !slices.Contains([]string{"", "clean", "notraw", "raw"}, o.lyrics):
		return o, errors.New("-lyrics is clean, notraw or raw")
	case !(o.each >= 0.5 && o.each <= 60) || !(o.minutes >= 1 && o.minutes <= 600):
		return o, errors.New("-minutes goes from 1 to 600, and -each from 0.5 to 60")
	case o.riddim < 1 || o.riddim > 20:
		return o, errors.New("-riddim goes from 1 to 20")
	}
	for i, v := range o.without {
		if v == "original" {
			o.without[i] = ""
		} else if !slices.Contains(music.Versions, v) {
			return o, fmt.Errorf("unknown version: %s. They are: original, %s", v, strings.Join(music.Versions, ", "))
		}
	}
	return o, nil
}

// lastFolder is the music folder that was last used in the window.
func lastFolder() string {
	var s struct {
		Source string `json:"source"`
	}
	if data, err := os.ReadFile(job.SettingsFile("")); err != nil || json.Unmarshal(data, &s) != nil {
		return ""
	}
	return s.Source
}

func setCommand(args []string, w io.Writer) error {
	o, err := parseSet(args)
	if err != nil {
		return err
	}
	if o.source == "" {
		if o.source = lastFolder(); o.source == "" {
			return errors.New("the music folder is missing")
		}
	}
	source, volume, err := win.CheckSource(o.source)
	if err != nil {
		return err
	}
	if o.saving && o.out == "" && !o.dryRun {
		if err := serato.CheckSeratoClosed(); err != nil {
			return err
		}
	}
	x, err := music.BuildIndex(source, nil, &music.Progress{})
	if err != nil {
		return err
	}
	var answer any
	switch {
	case o.finding:
		answer = findTracks(x, o)
	case o.browsing:
		answer = findFolders(x, o)
	case o.listing:
		answer, err = listTracks(x, o)
	case o.building:
		answer, err = proposeSet(x, o)
	default:
		answer, err = saveSet(x, o, volume)
	}
	if err != nil {
		return err
	}
	return writeJSON(w, answer)
}

// writeJSON only writes plain characters, so that no console spoils the accents.
func writeJSON(w io.Writer, answer any) error {
	var data strings.Builder
	e := json.NewEncoder(&data)
	e.SetIndent("", " ")
	e.SetEscapeHTML(false) // & is common in the names of folders
	if err := e.Encode(answer); err != nil {
		return err
	}
	var b strings.Builder
	for _, r := range data.String() {
		if r < 0x80 {
			b.WriteRune(r)
			continue
		}
		for _, u := range utf16.Encode([]rune{r}) {
			fmt.Fprintf(&b, `\u%04x`, u)
		}
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// mostFound is how many tracks are shown for each search.
const mostFound = 12

type found struct {
	Words  string       `json:"words"`
	Total  int          `json:"total"`
	Tracks []foundTrack `json:"tracks"` // the best ones first
}

// bestFirst puts first the files that are the most useful for a set: it needs the
// BPM, and the original is the most likely wish.
func bestFirst(a, b *music.Track) int {
	rank := func(t *music.Track) int {
		n := 0
		if t.BPM == 0 {
			n += 4
		}
		if t.Version != "" && t.Version != "intro" && t.Version != "edit" {
			n += 2
		} else if t.Version != "" {
			n++
		}
		return n
	}
	return cmp.Or(rank(a)-rank(b), b.Kbps-a.Kbps)
}

// The lists are made of short lines, so that a long one can still be read.
const mostListed, mostFolders = 200, 100

type listed struct {
	Total int      `json:"total"`
	From  int      `json:"from,omitempty"`
	Next  int      `json:"next,omitempty"` // value of -from for the rest
	Line  string   `json:"line"`           // what the lines are made of
	Lines []string `json:"lines"`
}

// findFolders lists the folders that have these words in their path, or the
// first level of the music folder for "." (PowerShell drops an empty text).
func findFolders(x *music.Index, o setOptions) any {
	total, root := map[string]int{}, x.Root()
	for _, t := range x.Tracks {
		for dir := path.Dir(t.Path); dir != root && dir != "."; dir = path.Dir(dir) {
			total[dir]++
		}
	}
	words := strings.Fields(serato.PathKey(strings.Join(o.folders, " ")))
	words = slices.DeleteFunc(words, func(w string) bool { return w == "." })
	l := listed{Line: "tracks | folder", Lines: []string{}}
	for _, dir := range slices.Sorted(maps.Keys(total)) {
		name := strings.TrimPrefix(strings.TrimPrefix(dir, root), "/")
		key := serato.PathKey(name)
		if len(words) == 0 && strings.Contains(name, "/") || slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(key, w) }) {
			continue
		}
		if l.Total++; len(l.Lines) < mostFolders {
			l.Lines = append(l.Lines, fmt.Sprintf("%d | %s", total[dir], name))
		}
	}
	return l
}

// listTracks lists the songs of some folders, or of some riddims, that can be
// used in a set. A song that is there several times is listed once.
func listTracks(x *music.Index, o setOptions) (any, error) {
	in, err := folderTicks(x, append(slices.Clone(o.in), o.list...))
	if err != nil {
		return nil, err
	}
	all := x.Usable(music.SetOptions{Folders: in, Words: o.lyrics, Without: o.without, Quality: o.quality})
	slices.SortStableFunc(all, bestFirst)
	songs, tracks := map[string]bool{}, []*music.Track{}
	for _, t := range all {
		if len(o.listRiddim) > 0 && !slices.ContainsFunc(o.listRiddim, func(name string) bool {
			words := strings.Fields(serato.PathKey(name))
			return len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(serato.PathKey(t.Riddim), w) })
		}) {
			continue
		}
		if key := music.SameSong(t); !songs[key] {
			songs[key] = true
			tracks = append(tracks, t)
		}
	}
	slices.SortStableFunc(tracks, func(a, b *music.Track) int {
		return cmp.Or(strings.Compare(serato.PathKey(a.Artist), serato.PathKey(b.Artist)), strings.Compare(serato.PathKey(a.Title), serato.PathKey(b.Title)))
	})
	l := listed{Total: len(tracks), From: o.from, Line: "id | artist | title | BPM | key | version", Lines: []string{}}
	for i := o.from - 1; i < len(tracks); i++ {
		if len(l.Lines) == mostListed {
			l.Next = i + 1
			break
		}
		t := tracks[i]
		l.Lines = append(l.Lines, fmt.Sprintf("%s | %s | %s | %v | %s | %s", trackID(t), t.Artist, t.Title, math.Round(t.BPM*10)/10, t.Key, cmp.Or(t.Version, "original")))
	}
	return l, nil
}

func findTracks(x *music.Index, o setOptions) any {
	out := []found{}
	for _, words := range o.find {
		all := x.Find(words, -1, nil)
		slices.SortStableFunc(all, bestFirst)
		f := found{Words: words, Total: len(all), Tracks: []foundTrack{}}
		for _, t := range all[:min(len(all), mostFound)] {
			f.Tracks = append(f.Tracks, shown(x, t))
		}
		out = append(out, f)
	}
	return map[string]any{"music": x.Source, "found": out}
}

// byID gives the tracks that have these ids, in the same order.
func byID(x *music.Index, ids []string) ([]*music.Track, error) {
	all := map[string]*music.Track{}
	for _, t := range x.Tracks {
		id := trackID(t)
		if other := all[id]; other != nil && slices.Contains(ids, id) {
			return nil, fmt.Errorf("two files have the id %s: %s and %s", id, other.Path, t.Path)
		}
		all[id] = t
	}
	var out []*music.Track
	for _, id := range ids {
		t := all[id]
		if t == nil {
			return nil, fmt.Errorf("no track has the id %s: search it again with -find", id)
		}
		out = append(out, t)
	}
	return out, nil
}

// folderTicks finds the folders of -in: a full path, or one from the music folder.
func folderTicks(x *music.Index, folders []string) (music.Ticks, error) {
	if len(folders) == 0 {
		return nil, nil
	}
	ticks := music.Ticks{}
	for _, f := range folders {
		full := strings.TrimSuffix(f, `"`)
		if !filepath.IsAbs(full) {
			full = filepath.Join(x.Source, full)
		}
		dir := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(full)), filepath.VolumeName(full)+"/")
		// the crates keep the case of the disk
		real := ""
		for _, t := range x.Tracks {
			if len(t.Path) > len(dir) && t.Path[len(dir)] == '/' && strings.EqualFold(t.Path[:len(dir)], dir) {
				real = t.Path[:len(dir)]
				break
			}
		}
		if real == "" || !strings.EqualFold(filepath.VolumeName(full), filepath.VolumeName(x.Source)) {
			return nil, fmt.Errorf("no music in this folder: %s", f)
		}
		ticks[real] = true
	}
	return ticks, nil
}

func proposeSet(x *music.Index, o setOptions) (any, error) {
	wanted, err := byID(x, o.set)
	if err != nil {
		return nil, err
	}
	for _, t := range wanted {
		if t.BPM == 0 {
			return nil, fmt.Errorf("%s (%s) has no BPM: analyze it in Serato, or choose another version", t.Title, trackID(t))
		}
	}
	prefer, err := byID(x, o.prefer)
	if err != nil {
		return nil, err
	}
	in, err := folderTicks(x, o.in)
	if err != nil {
		return nil, err
	}
	b, err := x.NewSet(wanted[0], music.SetOptions{Count: min(max(int(math.Round(o.minutes/o.each)), 2), 150), Gap: 3, Juggle: o.riddim,
		Direction: map[string]int{"up": 1, "down": -1}[o.tempo], Folders: in, Words: o.lyrics, Without: o.without, Quality: o.quality, Seed: o.another, Prefer: prefer})
	if err != nil {
		return nil, err
	}
	set, missed := b.Build(wanted[0], wanted[1:]...)
	rows, out := []foundTrack{}, []foundTrack{}
	for i, t := range set {
		row := shown(x, t)
		switch {
		case i == 0:
			row.Why = "first"
		case slices.Contains(wanted, t):
			row.Why = "wanted"
		case slices.Contains(prefer, t):
			row.Why = "preferred"
		}
		rows = append(rows, row)
	}
	for _, t := range missed {
		out = append(out, shown(x, t))
	}
	return map[string]any{"asked": b.O.Count, "count": len(rows), "missed": out, "tracks": rows, "alike": alikeSets(x, set, o)}, nil
}

// alikeSets looks for saved sets that have most of these tracks. Without a
// library, there is nothing to compare.
func alikeSets(x *music.Index, set []*music.Track, o setOptions) []music.Alike {
	j, err := job.Destination(filepath.VolumeName(x.Source), o.out)
	if err != nil {
		return []music.Alike{}
	}
	return x.AlikeSets(set, j.Target)
}

func saveSet(x *music.Index, o setOptions, volume string) (any, error) {
	tracks, err := byID(x, o.tracks)
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, t := range tracks {
		if slices.Contains(paths, t.Path) {
			return nil, fmt.Errorf("%s (%s) is there twice", t.Title, trackID(t))
		}
		paths = append(paths, t.Path)
	}
	j, err := job.Destination(volume, o.out)
	if err != nil {
		return nil, err
	}
	if j.Steps, err = music.SetSteps(o.name, paths, j.Target); err != nil {
		return nil, err
	}
	alike := x.AlikeSets(tracks, j.Target) // before this one is written
	backup := ""
	if !o.dryRun {
		if backup, err = job.NewJournal(o.out).Run("save a set", j, "music", x.Source); err != nil {
			if backup != "" {
				err = fmt.Errorf("%w (backup: %s)", err, backup)
			}
			return nil, err
		}
	}
	crate := strings.ReplaceAll(j.Steps[len(j.Steps)-1].Crate, "%%", " > ")
	return map[string]any{"saved": !o.dryRun, "crate": crate, "count": len(paths), "backup": backup, "alike": alike}, nil
}
