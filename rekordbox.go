package main

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// The format is described in "XML file format for playlists sharing", on
// https://rekordbox.com/en/support/developer/

type rbTrack struct {
	ID       int      `xml:"TrackID,attr"`
	Name     string   `xml:"Name,attr"`
	Artist   string   `xml:"Artist,attr,omitempty"`
	Kind     string   `xml:"Kind,attr,omitempty"`
	Size     int64    `xml:"Size,attr"`
	BPM      string   `xml:"AverageBpm,attr,omitempty"`
	Tonality string   `xml:"Tonality,attr,omitempty"`
	Location string   `xml:"Location,attr"`
	Marks    []rbMark `xml:"POSITION_MARK"`
}

// rbMark is a hot cue, or a loop kept as a memory loop.
type rbMark struct {
	Name  string `xml:"Name,attr"`
	Type  int    `xml:"Type,attr"`  // 0 cue, 4 loop
	Start string `xml:"Start,attr"` // seconds
	End   string `xml:"End,attr,omitempty"`
	Num   int    `xml:"Num,attr"` // hot cue from 0, or -1
	Red   byte   `xml:"Red,attr"`
	Green byte   `xml:"Green,attr"`
	Blue  byte   `xml:"Blue,attr"`
}

// rbMarks converts the marks of Serato. Both programs number hot cues alike,
// but Serato has separate places for loops: they become memory loops.
func rbMarks(marks []mark) []rbMark {
	seconds := func(ms uint32) string { return fmt.Sprintf("%d.%03d", ms/1000, ms%1000) }
	var out []rbMark
	used := map[int]bool{}
	for _, m := range marks {
		r := rbMark{Name: xmlText(m.name), Start: seconds(m.start), Num: m.slot, Red: m.color[0], Green: m.color[1], Blue: m.color[2]}
		if m.loop {
			r.Type, r.End, r.Num = 4, seconds(m.end), -1
		} else if m.slot > 7 || used[m.slot] {
			continue
		} else {
			used[m.slot] = true
		}
		out = append(out, r)
	}
	return out
}

type rbKey struct {
	Key int `xml:"Key,attr"`
}

// rbNode is a folder, which holds other nodes, or a playlist, which holds tracks.
type rbNode struct {
	Type    int      `xml:"Type,attr"` // 0 folder, 1 playlist
	Name    string   `xml:"Name,attr"`
	Count   *int     `xml:"Count,attr,omitempty"`
	KeyType *int     `xml:"KeyType,attr,omitempty"`
	Entries *int     `xml:"Entries,attr,omitempty"`
	Nodes   []rbNode `xml:"NODE"`
	Tracks  []rbKey  `xml:"TRACK"`
}

type rbFile struct {
	XMLName xml.Name `xml:"DJ_PLAYLISTS"`
	Version string   `xml:"Version,attr"`
	Product struct {
		Name    string `xml:"Name,attr"`
		Version string `xml:"Version,attr"`
		Company string `xml:"Company,attr"`
	} `xml:"PRODUCT"`
	Collection struct {
		Entries int       `xml:"Entries,attr"`
		Tracks  []rbTrack `xml:"TRACK"`
	} `xml:"COLLECTION"`
	Playlists struct {
		Root rbNode `xml:"NODE"`
	} `xml:"PLAYLISTS"`
}

type rbResult struct {
	Tracks    int `json:"tracks"`
	Playlists int `json:"playlists"`
	Missing   int `json:"missing"` // tracks of the crates whose file is gone
	NoBPM     int `json:"noBpm"`
	Cued      int `json:"cued"` // tracks with cue points or loops
	Cues      int `json:"cues"`
	Loops     int `json:"loops"`
}

var rbKind = map[string]string{".mp3": "MP3 File", ".wav": "WAV File", ".flac": "FLAC File", ".m4a": "M4A File",
	".aac": "AAC File", ".aif": "AIFF File", ".aiff": "AIFF File", ".ogg": "OGG File"}

// rekordboxFile builds the collection from folders or crates. Tracks that are
// not in the index, from crates that use another folder, are read here.
func rekordboxFile(x *index, folders []folder) (rbFile, rbResult) {
	var f rbFile
	var res rbResult
	f.Version = "1.0.0"
	f.Product.Name, f.Product.Version, f.Product.Company = "RiddimCrate", "1.0", ""

	volume := filepath.VolumeName(x.source)
	known := make(map[string]*track, len(x.tracks))
	for _, t := range x.tracks {
		known[pathKey(t.path)] = t
	}
	ids := map[string]int{} // 0 for a missing file
	id := func(p string) int {
		key := pathKey(p)
		if n, ok := ids[key]; ok {
			return n
		}
		t := known[key]
		if t == nil {
			if t = readTrack(volume, p); t == nil {
				res.Missing++
				ids[key] = 0
				return 0
			}
		}
		n := len(f.Collection.Tracks) + 1
		ids[key] = n
		r := rbTrack{ID: n, Name: xmlText(t.title), Artist: xmlText(t.artist), Kind: rbKind[strings.ToLower(path.Ext(t.path))],
			Size: t.size, Tonality: t.key, Location: rbLocation(volume, t.path), Marks: rbMarks(t.marks)}
		if len(r.Marks) > 0 {
			res.Cued++
		}
		for _, m := range r.Marks {
			if m.Type == 4 {
				res.Loops++
			} else {
				res.Cues++
			}
		}
		if t.bpm > 0 {
			r.BPM = strconv.FormatFloat(math.Round(t.bpm*100)/100, 'f', 2, 64)
		} else {
			res.NoBPM++
		}
		f.Collection.Tracks = append(f.Collection.Tracks, r)
		return n
	}

	// a crate can hold both tracks and crates, a rekordbox folder cannot
	type branch struct {
		name     string
		tracks   []string
		children []*branch
	}
	root := &branch{}
	byName := map[string]*branch{"": root}
	var place func(crate string) *branch
	place = func(crate string) *branch {
		if b := byName[pathKey(crate)]; b != nil {
			return b
		}
		above, name := "", crate
		if cut := strings.LastIndex(crate, "%%"); cut >= 0 {
			above, name = crate[:cut], crate[cut+2:]
		}
		b := &branch{name: name}
		byName[pathKey(crate)] = b
		p := place(above)
		p.children = append(p.children, b)
		return b
	}
	for _, d := range folders {
		b := place(d.crate)
		b.tracks = append(b.tracks, d.tracks...)
	}

	playlist := func(name string, tracks []string) (rbNode, bool) {
		n := rbNode{Type: 1, Name: name, KeyType: new(int), Entries: new(int)}
		seen := map[int]bool{}
		for _, p := range tracks {
			if k := id(p); k > 0 && !seen[k] {
				seen[k] = true
				n.Tracks = append(n.Tracks, rbKey{k})
			}
		}
		*n.Entries = len(n.Tracks)
		return n, len(n.Tracks) > 0
	}
	var nodes func(b *branch) []rbNode
	nodes = func(b *branch) []rbNode {
		var out []rbNode
		used := map[string]bool{} // two nodes side by side cannot have the same name
		add := func(n rbNode) {
			name := n.Name
			for i := 2; used[pathKey(n.Name)]; i++ {
				n.Name = fmt.Sprintf("%s (%d)", name, i)
			}
			used[pathKey(n.Name)] = true
			out = append(out, n)
		}
		if len(b.children) > 0 && len(b.tracks) > 0 {
			if n, ok := playlist("All - "+xmlText(b.name), b.tracks); ok {
				res.Playlists++
				add(n)
			}
		}
		for _, c := range b.children {
			name := xmlText(c.name)
			if len(c.children) > 0 {
				if inside := nodes(c); len(inside) > 0 {
					count := len(inside)
					add(rbNode{Name: name, Count: &count, Nodes: inside})
				}
			} else if n, ok := playlist(name, c.tracks); ok {
				res.Playlists++
				add(n)
			}
		}
		return out
	}
	f.Playlists.Root = rbNode{Name: "ROOT", Nodes: nodes(root)}
	count := len(f.Playlists.Root.Nodes)
	f.Playlists.Root.Count = &count
	f.Collection.Entries = len(f.Collection.Tracks)
	res.Tracks = f.Collection.Entries
	return f, res
}

// readTrack reads a file that is not in the index; nil if it is not there.
func readTrack(volume, p string) *track {
	file := volume + `\` + filepath.FromSlash(p)
	info, err := os.Stat(file)
	if err != nil || !info.Mode().IsRegular() {
		return nil
	}
	t := &track{path: p, size: info.Size()}
	if isMP3(p) {
		if tg, _, err := audioOf(file, t.size); err == nil {
			t.tags = tg
		}
	}
	if t.title == "" {
		t.title = strings.TrimSuffix(path.Base(p), path.Ext(p))
	}
	return t
}

// rbLocation returns the address of a file, with all but plain characters
// encoded.
func rbLocation(volume, p string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.WriteString("file://localhost/" + volume + "/")
	for i := 0; i < len(p); i++ {
		c := p[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~/", c) >= 0 {
			b.WriteByte(c)
		} else {
			b.Write([]byte{'%', hex[c>>4], hex[c&15]})
		}
	}
	return b.String()
}

// xmlText leaves out the control characters, which XML does not allow.
func xmlText(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r == 0xfffe || r == 0xffff {
			return -1
		}
		return r
	}, s))
}

func (f rbFile) write(w io.Writer) error {
	b := bufio.NewWriter(w)
	b.WriteString(xml.Header)
	e := xml.NewEncoder(b)
	e.Indent("", " ")
	if err := e.Encode(f); err != nil {
		return err
	}
	return b.Flush()
}

// save writes the file through a temporary one, so that it is never half written.
func (f rbFile) save(file string) error {
	tmp, err := os.Create(file + ".tmp")
	if err != nil {
		return err
	}
	err = f.write(tmp)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// crateFolders reads all the crates of the Serato library.
func crateFolders(target string) ([]folder, error) {
	files, err := os.ReadDir(target)
	if err != nil {
		return nil, err
	}
	var out []folder
	for _, d := range files {
		name, ok := strings.CutSuffix(d.Name(), ".crate")
		if !ok {
			continue
		}
		data, err := os.ReadFile(filepath.Join(target, d.Name()))
		if err != nil {
			return nil, err
		}
		tracks, err := cratePaths(data)
		if err != nil {
			continue // an unreadable crate is left alone
		}
		out = append(out, folder{crate: name, tracks: tracks})
	}
	sort.SliceStable(out, func(i, j int) bool { // "%" would come after "." and so on
		return strings.ReplaceAll(pathKey(out[i].crate), "%%", "\x00") < strings.ReplaceAll(pathKey(out[j].crate), "%%", "\x00")
	})
	return out, nil
}
