package music

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"strings"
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
