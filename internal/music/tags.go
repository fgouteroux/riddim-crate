package music

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf16"
)

// tags is what the program reads from an MP3. Files are only opened for reading.
type tags struct {
	Title  string
	Artist string
	BPM    float64 // 0 if unknown
	Key    string  // Camelot notation such as 8A, or "" if unknown

	grid     bool   // has a Serato beatgrid
	cues     string // cue points and loops saved by Serato
	CueCount int
	marks    []mark // the same, decoded
}

const maxFrame = 1 << 20 // larger frames are pictures

// parseID3 reads the ID3v2 tag at the start of a file. A file without a tag
// gives empty tags.
func parseID3(r io.ReaderAt) (tags, error) {
	var t tags
	w := window{r: r}
	head, err := w.get(0, 10)
	if errors.Is(err, io.EOF) {
		return t, nil
	} else if err != nil {
		return t, err
	}
	version, flags := head[3], head[5]
	if string(head[:3]) != "ID3" || version < 2 || version > 4 {
		return t, nil
	}
	pos, end := int64(10), int64(10+syncsafe(head[6:10]))

	if flags&0x80 != 0 && version < 4 {
		// the whole tag is escaped: decode it first
		raw := make([]byte, min(end-pos, 16<<20))
		n, err := r.ReadAt(raw, pos)
		if err != nil && !errors.Is(err, io.EOF) {
			return t, err
		}
		raw = unescape(raw[:n])
		w = window{r: bytes.NewReader(raw)}
		pos, end = 0, int64(len(raw))
	}
	if flags&0x40 != 0 && version > 2 { // extended header
		b, err := w.get(pos, 4)
		if err != nil {
			return t, nil
		}
		if version == 4 {
			pos += int64(syncsafe(b))
		} else {
			pos += 4 + int64(binary.BigEndian.Uint32(b))
		}
	}

	var serato float64
	header := int64(10)
	if version == 2 {
		header = 6
	}
	for pos+header <= end {
		h, err := w.get(pos, int(header))
		if err != nil || h[0] == 0 {
			break // end of the file, or padding
		}
		var id string
		var size int64
		var format byte
		switch version {
		case 2:
			id = string(h[:3])
			size = int64(h[3])<<16 | int64(h[4])<<8 | int64(h[5])
		case 3:
			id, format = string(h[:4]), h[9]
			size = int64(binary.BigEndian.Uint32(h[4:8]))
		default:
			id, format = string(h[:4]), h[9]
			size = w.size24(h[4:8], pos+header, end)
		}
		pos += header
		if size > end-pos {
			break
		}
		if wanted[id] && size > 1 && size <= maxFrame {
			body, err := w.get(pos, int(size))
			if err != nil {
				break
			}
			if version == 4 {
				if format&0x01 != 0 && len(body) > 4 {
					body = body[4:]
				}
				if format&0x02 != 0 || flags&0x80 != 0 {
					body = unescape(body)
				}
			}
			switch id {
			case "TIT2", "TT2":
				t.Title = frameText(body)
			case "TPE1", "TP1":
				t.Artist = frameText(body)
			case "TBPM", "TBP":
				t.BPM = parseBPM(frameText(body))
			case "TKEY", "TKE":
				t.Key = Camelot(frameText(body))
			case "GEOB", "GEO":
				if v := autotagsBPM(body); v > 0 {
					serato = v
				}
				if s, n, marks := cueEntries(body); n > 0 {
					t.cues, t.CueCount, t.marks = s, n, marks
				}
				if bytes.Contains(body, []byte("Serato BeatGrid\x00")) {
					t.grid = true
				}
			}
		}
		pos += size
	}
	if t.BPM == 0 {
		t.BPM = serato
	}
	return t, nil
}

var wanted = map[string]bool{
	"TIT2": true, "TPE1": true, "TBPM": true, "TKEY": true, "GEOB": true,
	"TT2": true, "TP1": true, "TBP": true, "TKE": true, "GEO": true,
}

// window reads a file by blocks, so that pictures can be skipped unread.
type window struct {
	r     io.ReaderAt
	start int64
	buf   []byte
}

func (w *window) get(pos int64, n int) ([]byte, error) {
	if pos < w.start || pos+int64(n) > w.start+int64(len(w.buf)) {
		buf := make([]byte, max(n, 16<<10))
		got, err := w.r.ReadAt(buf, pos)
		if err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		w.start, w.buf = pos, buf[:got]
		if got < n {
			return nil, io.EOF
		}
	}
	i := pos - w.start
	return w.buf[i : i+int64(n)], nil
}

// size24 decodes a frame size of ID3v2.4. Some programs write it the ID3v2.3
// way: the right reading is the one followed by another frame.
func (w *window) size24(b []byte, body, end int64) int64 {
	plain := int64(binary.BigEndian.Uint32(b))
	if (b[0]|b[1]|b[2]|b[3])&0x80 != 0 {
		return plain
	}
	safe := int64(syncsafe(b))
	if safe == plain || w.frameAt(body+safe, end) || !w.frameAt(body+plain, end) {
		return safe
	}
	return plain
}

func (w *window) frameAt(pos, end int64) bool {
	if pos == end {
		return true
	}
	if pos+10 > end {
		return false
	}
	saved := *w
	defer func() { *w = saved }()
	b, err := w.get(pos, 4)
	if err != nil {
		return false
	}
	if b[0] == 0 {
		return true
	}
	for _, c := range b {
		if (c < 'A' || c > 'Z') && (c < '0' || c > '9') {
			return false
		}
	}
	return true
}

func syncsafe(b []byte) int {
	return int(b[0]&0x7f)<<21 | int(b[1]&0x7f)<<14 | int(b[2]&0x7f)<<7 | int(b[3]&0x7f)
}

func unescape(b []byte) []byte {
	return bytes.ReplaceAll(b, []byte{0xff, 0}, []byte{0xff})
}

// frameText decodes a text frame: an encoding byte, then the text.
func frameText(b []byte) string {
	enc, b := b[0], b[1:]
	var s string
	switch enc {
	case 1, 2:
		var order binary.ByteOrder = binary.BigEndian
		if enc == 1 {
			order = binary.LittleEndian
		}
		if len(b) >= 2 {
			if b[0] == 0xff && b[1] == 0xfe {
				order, b = binary.LittleEndian, b[2:]
			} else if b[0] == 0xfe && b[1] == 0xff {
				order, b = binary.BigEndian, b[2:]
			}
		}
		units := make([]uint16, len(b)/2)
		for i := range units {
			units[i] = order.Uint16(b[2*i:])
		}
		s = string(utf16.Decode(units))
	case 3:
		s = strings.ToValidUTF8(string(b), "")
	default:
		runes := make([]rune, len(b))
		for i, c := range b {
			runes[i] = rune(c)
		}
		s = string(runes)
	}
	s, _, _ = strings.Cut(s, "\x00") // only the first value
	return strings.TrimSpace(s)
}

// autotagsBPM reads the BPM that Serato keeps in its own frame, for files where
// it is not in the standard one.
func autotagsBPM(b []byte) float64 {
	name := []byte("Serato Autotags\x00")
	i := bytes.Index(b, name)
	if i < 0 || len(b) < i+len(name)+3 {
		return 0
	}
	text, _, _ := bytes.Cut(b[i+len(name)+2:], []byte{0})
	return parseBPM(string(text))
}

func parseBPM(s string) float64 {
	v, err := strconv.ParseFloat(strings.Replace(strings.TrimSpace(s), ",", ".", 1), 64)
	if err != nil || !(v >= 40 && v <= 250) { // not a usable tempo
		return 0
	}
	return v
}

// camelot numbers of the minor and major keys, by semitone from C
var (
	minorKeys = [12]int{5, 12, 7, 2, 9, 4, 11, 6, 1, 8, 3, 10}
	majorKeys = [12]int{8, 3, 10, 5, 12, 7, 2, 9, 4, 11, 6, 1}
)

// Camelot converts a key such as Am, F#m, Ebmin, 8A or 1m to Camelot notation.
func Camelot(s string) string {
	s = strings.NewReplacer(" ", "", "♯", "#", "♭", "b").Replace(strings.TrimSpace(s))
	if s == "" {
		return ""
	}
	if s[0] >= '0' && s[0] <= '9' {
		n, err := strconv.Atoi(s[:len(s)-1])
		if err != nil || n < 1 || n > 12 {
			return ""
		}
		switch s[len(s)-1] {
		case 'A', 'a':
			return strconv.Itoa(n) + "A"
		case 'B', 'b':
			return strconv.Itoa(n) + "B"
		case 'm': // Open Key notation
			return strconv.Itoa((n+6)%12+1) + "A"
		case 'd':
			return strconv.Itoa((n+6)%12+1) + "B"
		}
		return ""
	}
	note := strings.IndexByte("C D EF G A B", s[0]&^0x20)
	if note < 0 || s[0] == ' ' {
		return ""
	}
	s = s[1:]
	if rest, ok := strings.CutPrefix(s, "#"); ok {
		note, s = note+1, rest
	} else if rest, ok := strings.CutPrefix(s, "b"); ok {
		note, s = note+11, rest
	}
	note %= 12
	switch {
	case s == "m" || strings.EqualFold(s, "min") || strings.EqualFold(s, "minor"):
		return strconv.Itoa(minorKeys[note]) + "A"
	case s == "" || s == "M" || strings.EqualFold(s, "maj") || strings.EqualFold(s, "major"):
		return strconv.Itoa(majorKeys[note]) + "B"
	}
	return ""
}

// compatible reports whether two Camelot keys mix well: the same key, a
// neighbour on the wheel, or the relative major or minor.
func compatible(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	na, _ := strconv.Atoi(a[:len(a)-1])
	nb, _ := strconv.Atoi(b[:len(b)-1])
	if a[len(a)-1] != b[len(b)-1] {
		return na == nb
	}
	d := (na - nb + 12) % 12
	return d == 0 || d == 1 || d == 11
}

func isMP3(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".mp3")
}
