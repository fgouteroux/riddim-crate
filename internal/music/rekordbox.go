package music

import (
	"bufio"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/serato"
)

// The format is described in "XML file format for playlists sharing", on
// https://rekordbox.com/en/support/developer/

type RekordboxTrack struct {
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

// RekordboxNode is a folder, which holds other nodes, or a playlist, which holds tracks.
type RekordboxNode struct {
	Type    int             `xml:"Type,attr"` // 0 folder, 1 playlist
	Name    string          `xml:"Name,attr"`
	Count   *int            `xml:"Count,attr,omitempty"`
	KeyType *int            `xml:"KeyType,attr,omitempty"`
	Entries *int            `xml:"Entries,attr,omitempty"`
	Nodes   []RekordboxNode `xml:"NODE"`
	Tracks  []rbKey         `xml:"TRACK"`
}

type RekordboxFile struct {
	XMLName xml.Name `xml:"DJ_PLAYLISTS"`
	Version string   `xml:"Version,attr"`
	Product struct {
		Name    string `xml:"Name,attr"`
		Version string `xml:"Version,attr"`
		Company string `xml:"Company,attr"`
	} `xml:"PRODUCT"`
	Collection struct {
		Entries int              `xml:"Entries,attr"`
		Tracks  []RekordboxTrack `xml:"TRACK"`
	} `xml:"COLLECTION"`
	Playlists struct {
		Root RekordboxNode `xml:"NODE"`
	} `xml:"PLAYLISTS"`
}

type RekordboxResult struct {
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

// NewRekordboxFile builds the collection from folders or crates. Tracks that are
// not in the index, from crates that use another folder, are read here.
func NewRekordboxFile(x *Index, folders []serato.Folder) (RekordboxFile, RekordboxResult) {
	var f RekordboxFile
	var res RekordboxResult
	f.Version = "1.0.0"
	f.Product.Name, f.Product.Version, f.Product.Company = "RiddimCrate", "1.0", ""

	volume := disk.Of(x.Source)
	known := make(map[string]*Track, len(x.Tracks))
	for _, t := range x.Tracks {
		known[serato.PathKey(t.Path)] = t
	}
	ids := map[string]int{} // 0 for a missing file
	id := func(p string) int {
		key := serato.PathKey(p)
		if n, ok := ids[key]; ok {
			return n
		}
		t := known[key]
		if t == nil {
			if t = readTrack(x.File(p), p); t == nil {
				res.Missing++
				ids[key] = 0
				return 0
			}
		}
		n := len(f.Collection.Tracks) + 1
		ids[key] = n
		r := RekordboxTrack{ID: n, Name: xmlText(t.Title), Artist: xmlText(t.Artist), Kind: rbKind[strings.ToLower(path.Ext(t.Path))],
			Size: t.Size, Tonality: t.Key, Location: rbLocation(volume, t.Path), Marks: rbMarks(t.marks)}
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
		if t.BPM > 0 {
			r.BPM = strconv.FormatFloat(math.Round(t.BPM*100)/100, 'f', 2, 64)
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
		if b := byName[serato.PathKey(crate)]; b != nil {
			return b
		}
		above, name := "", crate
		if cut := strings.LastIndex(crate, "%%"); cut >= 0 {
			above, name = crate[:cut], crate[cut+2:]
		}
		b := &branch{name: name}
		byName[serato.PathKey(crate)] = b
		p := place(above)
		p.children = append(p.children, b)
		return b
	}
	for _, d := range folders {
		b := place(d.Crate)
		b.tracks = append(b.tracks, d.Tracks...)
	}

	playlist := func(name string, tracks []string) (RekordboxNode, bool) {
		n := RekordboxNode{Type: 1, Name: name, KeyType: new(int), Entries: new(int)}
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
	var nodes func(b *branch) []RekordboxNode
	nodes = func(b *branch) []RekordboxNode {
		var out []RekordboxNode
		used := map[string]bool{} // two nodes side by side cannot have the same name
		add := func(n RekordboxNode) {
			name := n.Name
			for i := 2; used[serato.PathKey(n.Name)]; i++ {
				n.Name = fmt.Sprintf("%s (%d)", name, i)
			}
			used[serato.PathKey(n.Name)] = true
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
					add(RekordboxNode{Name: name, Count: &count, Nodes: inside})
				}
			} else if n, ok := playlist(name, c.tracks); ok {
				res.Playlists++
				add(n)
			}
		}
		return out
	}
	f.Playlists.Root = RekordboxNode{Name: "ROOT", Nodes: nodes(root)}
	count := len(f.Playlists.Root.Nodes)
	f.Playlists.Root.Count = &count
	f.Collection.Entries = len(f.Collection.Tracks)
	res.Tracks = f.Collection.Entries
	return f, res
}

// SetFile makes the file of one set, as a playlist beside the other sets.
func SetFile(x *Index, name string, tracks []string) (RekordboxFile, RekordboxResult) {
	return NewRekordboxFile(x, []serato.Folder{{Crate: SetCrate + "%%" + serato.CrateName(name), Tracks: tracks}})
}

// AddSet puts the playlist of a file made by SetFile in this one, and returns
// its name. Nothing else is lost: another set of the same name is kept, and the
// new one gets a number, unless both hold the same tracks in the same order.
func (f *RekordboxFile) AddSet(from RekordboxFile) string {
	at, last := map[string]int{}, 0
	for i, t := range f.Collection.Tracks {
		at[t.Location] = i
		last = max(last, t.ID)
	}
	ids := map[int]int{}
	for _, t := range from.Collection.Tracks {
		old := t.ID
		if i, ok := at[t.Location]; ok {
			t.ID = f.Collection.Tracks[i].ID
			f.Collection.Tracks[i] = t // as it is now
		} else {
			last++
			t.ID = last
			f.Collection.Tracks = append(f.Collection.Tracks, t)
		}
		ids[old] = t.ID
	}
	f.Collection.Entries = len(f.Collection.Tracks)

	set := from.Playlists.Root.Nodes[0].Nodes[0]
	set.Tracks = slices.Clone(set.Tracks)
	for i, k := range set.Tracks {
		set.Tracks[i].Key = ids[k.Key]
	}
	root := &f.Playlists.Root
	i := slices.IndexFunc(root.Nodes, func(n RekordboxNode) bool { return serato.PathKey(n.Name) == serato.PathKey(SetCrate) })
	if i < 0 {
		i = len(root.Nodes)
		root.Nodes = append(root.Nodes, RekordboxNode{Name: SetCrate})
	} else if list := root.Nodes[i]; list.Type == 1 { // the crate of the sets, without any set
		list.Name = "All - " + list.Name
		root.Nodes[i] = RekordboxNode{Name: SetCrate, Nodes: []RekordboxNode{list}}
	}
	sets, name := &root.Nodes[i], set.Name
	for n := 2; ; n++ {
		same := slices.IndexFunc(sets.Nodes, func(o RekordboxNode) bool { return serato.PathKey(o.Name) == serato.PathKey(set.Name) })
		if same < 0 {
			sets.Nodes = append(sets.Nodes, set)
			break
		}
		if o := sets.Nodes[same]; o.Type == 1 && slices.Equal(o.Tracks, set.Tracks) {
			set.Name = o.Name
			break
		}
		set.Name = fmt.Sprintf("%s (%d)", name, n)
	}
	inSets, inRoot := len(sets.Nodes), len(root.Nodes)
	sets.Count, root.Count = &inSets, &inRoot
	return set.Name
}

// ReadRekordboxFile reads a file that Save wrote.
func ReadRekordboxFile(file string) (RekordboxFile, error) {
	var f RekordboxFile
	data, err := os.ReadFile(file)
	if err == nil {
		err = xml.Unmarshal(data, &f)
	}
	return f, err
}

// rbLocation returns the address of a file, with all but plain characters
// encoded.
func rbLocation(volume, p string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	b.WriteString("file://localhost/")
	folder := strings.Trim(filepath.ToSlash(volume), "/") // "E:", "Volumes/NAME", or "" for the disk of a Mac
	if folder != "" {
		folder += "/"
	}
	p = folder + p
	for i := 0; i < len(p); i++ {
		c := p[i]
		if i < len(folder) && c == ':' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-._~/", c) >= 0 {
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

func (f RekordboxFile) write(w io.Writer) error {
	b := bufio.NewWriter(w)
	b.WriteString(xml.Header)
	e := xml.NewEncoder(b)
	e.Indent("", " ")
	if err := e.Encode(f); err != nil {
		return err
	}
	return b.Flush()
}

// Save writes the file through a temporary one, so that it is never half written.
func (f RekordboxFile) Save(file string) error {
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
		return err
	}
	disk.DropMark(file)
	return nil
}
