package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// frame3 is what the header of an MP3 frame tells.
type frame3 struct {
	size    int // in bytes
	bitrate int // in bit/s
	rate    int // samples per second
	samples int // in the frame
}

// soundLength returns the length of an MP3 in seconds, and its mean bitrate in
// kbit/s, from its first frame. Both are 0 if they are unknown.
func soundLength(r io.ReaderAt, a audio) (float64, int) {
	b := make([]byte, min(a.size, blockSize))
	n, err := r.ReadAt(b, a.start)
	if err != nil && err != io.EOF {
		return 0, 0
	}
	b = b[:n]
	at := findFrames(b)
	if at < 0 {
		return 0, 0
	}
	f := parseFrame(b[at:])
	if frames := declaredFrames(b[at:]); frames > 0 {
		seconds := float64(frames) * float64(f.samples) / float64(f.rate)
		// a wrong count gives an impossible bitrate
		if kbps := float64(a.size) * 8 / seconds / 1000; kbps >= 8 && kbps <= 460 {
			return seconds, int(math.Round(kbps))
		}
	}
	return float64(a.size-int64(at)) * 8 / float64(f.bitrate), f.bitrate / 1000
}

// declaredFrames returns the number of frames written by the encoder in the
// first one, or 0.
func declaredFrames(b []byte) uint32 {
	b = b[:min(len(b), 200)]
	for _, name := range []string{"Xing", "Info"} {
		if i := bytes.Index(b, []byte(name)); i >= 0 && len(b) >= i+12 && b[i+7]&1 != 0 {
			return binary.BigEndian.Uint32(b[i+8:])
		}
	}
	if i := bytes.Index(b, []byte("VBRI")); i >= 0 && len(b) >= i+18 {
		return binary.BigEndian.Uint32(b[i+14:])
	}
	return 0
}

// eachBox calls visit with the name and the content of the boxes of an M4A,
// also those inside the boxes that lead to the sound. It returns false if the
// file is not made of boxes up to its end.
func eachBox(r io.ReaderAt, size int64, visit func(name string, start, end int64)) bool {
	head := make([]byte, 16)
	at := int64(0)
	for at+8 <= size {
		if n, _ := r.ReadAt(head, at); n < 8 {
			return false
		}
		body, n := at+8, int64(binary.BigEndian.Uint32(head))
		switch n {
		case 0: // up to the end
			n = size - at
		case 1:
			body, n = at+16, int64(binary.BigEndian.Uint64(head[8:]))
		}
		if n < body-at || n > size-at {
			return false
		}
		switch name := string(head[4:8]); name {
		case "moov", "trak", "mdia", "minf": // their boxes come next
			at = body
		default:
			visit(name, body, at+n)
			at += n
		}
	}
	return at == size && size > 0
}

// m4aSound returns the parts of an M4A that make its sound: the data and the
// tables to find it. The tags are left out. It is empty if they are not found.
func m4aSound(r io.ReaderAt, size int64) []audio {
	var parts []audio
	data, tables := false, false
	whole := eachBox(r, size, func(name string, start, end int64) {
		if name == "mdat" || name == "stbl" {
			parts = append(parts, audio{start: start, size: end - start})
			data, tables = data || name == "mdat", tables || name == "stbl"
		}
	})
	if !whole || !data || !tables {
		return nil
	}
	return parts
}

// m4aLength returns the length of an M4A in seconds, and its mean bitrate in
// kbit/s. Both are 0 if they are unknown.
func m4aLength(r io.ReaderAt, size int64) (float64, int) {
	var seconds float64
	var sound int64
	eachBox(r, size, func(name string, start, end int64) {
		switch name {
		case "mdat":
			sound += end - start
		case "mvhd":
			b := make([]byte, 32)
			if _, err := r.ReadAt(b, start); err != nil {
				return
			}
			scale, length := binary.BigEndian.Uint32(b[12:]), uint64(binary.BigEndian.Uint32(b[16:]))
			if b[0] == 1 {
				scale, length = binary.BigEndian.Uint32(b[20:]), binary.BigEndian.Uint64(b[24:])
			}
			if scale > 0 {
				seconds = float64(length) / float64(scale)
			}
		}
	})
	if seconds <= 0 || sound == 0 {
		return 0, 0
	}
	return seconds, int(math.Round(float64(sound) * 8 / seconds / 1000))
}

type detailRow struct {
	Path    string  `json:"path"`
	Seconds float64 `json:"seconds"`
	Kbps    int     `json:"kbps"`
}

// copyDetails returns the length and the quality of some tracks.
func (g *gui) copyDetails(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	rows := []detailRow{}
	for _, p := range req.Tracks {
		t := x.byPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		row := detailRow{Path: p}
		ext := strings.ToLower(path.Ext(p))
		if ext == ".mp3" || ext == ".m4a" {
			if f, err := os.Open(filepath.VolumeName(x.source) + `\` + filepath.FromSlash(p)); err == nil {
				if ext == ".mp3" {
					row.Seconds, row.Kbps = soundLength(f, t.audio)
				} else {
					row.Seconds, row.Kbps = m4aLength(f, t.size)
				}
				f.Close()
			}
		}
		rows = append(rows, row)
	}
	return map[string]any{"rows": rows}, nil
}

// compareCopies compares the whole sound of the copies of a recording.
func (g *gui) compareCopies(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	req.Track = ""
	x, _, err := g.ready(req)
	if err != nil {
		return nil, err
	}
	var group []*track
	for _, p := range req.Tracks {
		t := x.byPath[p]
		if t == nil {
			return nil, errors.New("track not found")
		}
		group = append(group, t)
	}
	if len(group) < 2 {
		return nil, errors.New("no track selected")
	}
	same, err := identical(context.Background(), filepath.VolumeName(x.source)+`\`, [][]*track{group}, &g.progress)
	if err != nil {
		return nil, err
	}
	return map[string]any{"same": len(same) == 1 && len(same[0]) == len(group)}, nil
}
