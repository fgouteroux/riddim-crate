package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"
)

// The kinds of problems, the most serious first.
var problemKinds = []struct{ id, name string }{
	{"broken", "Unreadable"},
	{"cut", "Cut short"},
	{"damaged", "Damaged"},
	{"type", "Wrong file type"},
	{"path", "Path too long"},
	{"name", "Shortened name"},
	{"tags", "Missing title or artist"},
}

// problem is something wrong with a track.
type problem struct {
	kind, text string
}

type badTrack struct {
	*track
	text string
}

// problems checks all the tracks. Files are only read, and only in part: a
// small defect between the parts that are read is not noticed.
func (x *index) problems(p *progress) map[string][]badTrack {
	drive := filepath.VolumeName(x.source) + string(filepath.Separator)
	var todo []*track
	for _, t := range x.tracks {
		if !t.checked {
			todo = append(todo, t)
		}
	}
	p.done.Store(0)
	p.total.Store(int64(len(todo)))
	jobs := make(chan *track)
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for t := range jobs {
				t.sound = checkSound(drive+filepath.FromSlash(t.path), t.size)
				t.checked = true
				p.done.Add(1)
			}
		})
	}
	for _, t := range todo {
		jobs <- t
	}
	close(jobs)
	wg.Wait()

	out := map[string][]badTrack{}
	for _, t := range x.tracks {
		list := namingProblems(drive, t)
		if t.sound.kind != "" {
			list = append(list, t.sound)
		}
		for _, pr := range list {
			out[pr.kind] = append(out[pr.kind], badTrack{t, pr.text})
		}
	}
	for _, list := range out {
		sort.Slice(list, func(i, j int) bool { return list[i].path < list[j].path })
	}
	return out
}

var shortName = regexp.MustCompile(`^[^.]{1,6}~\d+$`)

func namingProblems(drive string, t *track) []problem {
	var out []problem
	// 260 characters, as Windows counts them, is the limit of many programs
	if n := len(utf16.Encode([]rune(drive + t.path))); n >= 260 {
		out = append(out, problem{"path", fmt.Sprintf("%d characters, many programs stop at 259", n)})
	}
	if base := path.Base(t.path); shortName.MatchString(strings.TrimSuffix(base, path.Ext(base))) {
		out = append(out, problem{"name", "the full name was lost"})
	}
	if t.read {
		switch {
		case t.noTitle && t.artist == "":
			out = append(out, problem{"tags", "no title, no artist"})
		case t.noTitle:
			out = append(out, problem{"tags", "no title"})
		case t.artist == "":
			out = append(out, problem{"tags", "no artist"})
		}
	}
	return out
}

// fileType recognizes a file by its first bytes.
func fileType(b []byte) string {
	has := func(at int, s string) bool { return len(b) >= at+len(s) && string(b[at:at+len(s)]) == s }
	switch {
	case has(0, "RIFF") && has(8, "WAVE"), has(0, "RF64"):
		return "WAV"
	case has(0, "FORM") && has(8, "AIF"):
		return "AIFF"
	case has(0, "fLaC"):
		return "FLAC"
	case has(0, "OggS"):
		return "OGG"
	case has(4, "ftyp"):
		return "M4A or MP4"
	case has(0, "0&\xb2u"):
		return "WMA"
	case has(0, "<!DO"), has(0, "<htm"), has(0, "<HTM"):
		return "web page"
	case has(0, "PK\x03\x04"):
		return "ZIP"
	case has(0, "Rar!"):
		return "RAR"
	}
	return ""
}

var typeOf = map[string]string{".wav": "WAV", ".flac": "FLAC", ".m4a": "M4A or MP4", ".aif": "AIFF", ".aiff": "AIFF", ".ogg": "OGG"}

func checkSound(file string, size int64) problem {
	if size == 0 {
		return problem{"broken", "empty file"}
	}
	f, err := os.Open(file)
	if err != nil {
		return problem{"broken", fmt.Sprintf("cannot be opened: %s", errText(err))}
	}
	defer f.Close()
	pr, err := checkReader(f, size, strings.ToLower(filepath.Ext(file)))
	if err != nil {
		return problem{"broken", fmt.Sprintf("cannot be read: %s", errText(err))}
	}
	return pr
}

// errText leaves out the path, which is already shown.
func errText(err error) string {
	var p *os.PathError
	if errors.As(err, &p) {
		err = p.Err
	}
	return err.Error()
}

const checkBlock = 16 << 10

func checkReader(r io.ReaderAt, size int64, ext string) (problem, error) {
	block := func(at int64) ([]byte, error) {
		b := make([]byte, min(checkBlock, size-at))
		n, err := r.ReadAt(b, at)
		if errors.Is(err, io.EOF) {
			err = nil
		}
		return b[:n], err
	}
	a := audio{size: size}
	if ext == ".mp3" {
		a = findAudio(r, size)
	}
	if a.size <= 0 {
		return problem{"broken", "no sound in the file"}, nil
	}
	head, err := block(a.start)
	if err != nil {
		return problem{}, err
	}
	kind := fileType(head)
	if ext != ".mp3" {
		want := typeOf[ext]
		switch {
		case want == "" || kind == want: // nothing to compare for .aac
			return problem{}, nil
		case kind != "":
			return problem{"type", fmt.Sprintf("the content is: %s", kind)}, nil
		case len(bytes.Trim(head, "\x00")) == 0:
			return problem{"broken", "contains only zeros"}, nil
		}
		return problem{"broken", fmt.Sprintf("not a valid %s file", want)}, nil
	}
	if kind == "WAV" && len(head) > 21 && head[20] == 0x55 && head[21] == 0 {
		return problem{"type", "MP3 inside a WAV file: it may play, or not"}, nil
	}
	if kind == "web page" || kind == "ZIP" || kind == "RAR" {
		return problem{"broken", fmt.Sprintf("not music, the content is: %s", kind)}, nil
	}
	if kind != "" {
		return problem{"type", fmt.Sprintf("the content is: %s", kind)}, nil
	}

	// an MP3 is a chain of short frames: look for it at several places
	first := findFrames(head)
	if first >= 0 {
		if have, want := a.size-int64(first), declaredSize(head[first:]); want > 0 && have < want-want/50-4096 {
			return problem{"cut", fmt.Sprintf("about %d%% of the track is missing", (want-have)*100/want)}, nil
		}
	}
	bad, good, zeros := 0, 0, 0
	for _, part := range []int64{10, 25, 40, 55, 70, 85} {
		if a.size < 4*checkBlock {
			break
		}
		b, err := block(a.start + a.size*part/100)
		if err != nil {
			return problem{}, err
		}
		if findFrames(b) >= 0 {
			good++
			continue
		}
		bad++
		if len(bytes.Trim(b, "\x00")) == 0 {
			zeros++
		}
	}
	switch {
	case first < 0 && good == 0:
		if len(bytes.Trim(head, "\x00")) == 0 && zeros == bad {
			return problem{"broken", "contains only zeros"}, nil
		}
		return problem{"broken", "no MP3 sound found"}, nil
	case bad > 0:
		if zeros == bad {
			return problem{"damaged", fmt.Sprintf("empty in %d of the %d places checked", bad, bad+good)}, nil
		}
		return problem{"damaged", fmt.Sprintf("unreadable in %d of the %d places checked", bad, bad+good)}, nil
	}
	return problem{}, nil
}

// findFrames returns the position of the first of 3 MP3 frames in a row, or -1.
func findFrames(b []byte) int {
	for i := 0; i+4 <= len(b); i++ {
		if b[i] != 0xff {
			continue
		}
		at, n := i, 0
		for n < 3 {
			size := frameSize(b[at:])
			if size == 0 || at+size+4 > len(b) || b[at+size] != 0xff || (b[at+size+1]^b[i+1])&0xfe != 0 {
				break
			}
			at += size
			n++
		}
		if n == 3 {
			return i
		}
	}
	return -1
}

var (
	rates    = [4]int{44100, 48000, 32000, 0}
	bitrates = map[[2]int][16]int{ // by MPEG version (1 or 2) and layer, in kbit/s
		{1, 1}: {0, 32, 64, 96, 128, 160, 192, 224, 256, 288, 320, 352, 384, 416, 448},
		{1, 2}: {0, 32, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320, 384},
		{1, 3}: {0, 32, 40, 48, 56, 64, 80, 96, 112, 128, 160, 192, 224, 256, 320},
		{2, 1}: {0, 32, 48, 56, 64, 80, 96, 112, 128, 144, 160, 176, 192, 224, 256},
		{2, 2}: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
		{2, 3}: {0, 8, 16, 24, 32, 40, 48, 56, 64, 80, 96, 112, 128, 144, 160},
	}
)

// frameSize returns the size of the MP3 frame that starts b, or 0.
func frameSize(b []byte) int { return parseFrame(b).size }

// parseFrame reads the header of the MP3 frame that starts b. It is empty if
// there is none.
func parseFrame(b []byte) (f frame3) {
	if len(b) < 4 || b[0] != 0xff || b[1]&0xe0 != 0xe0 {
		return f
	}
	version, layer := b[1]>>3&3, 4-int(b[1]>>1&3)
	if version == 1 || layer == 4 {
		return f
	}
	rate, family := rates[b[2]>>2&3], 1
	if version != 3 {
		family = 2
		rate /= 2
		if version == 0 {
			rate /= 2
		}
	}
	bitrate := bitrates[[2]int{family, layer}][b[2]>>4] * 1000
	if rate == 0 || bitrate == 0 {
		return f
	}
	padding := int(b[2] >> 1 & 1)
	f = frame3{size: 144*bitrate/rate + padding, bitrate: bitrate, rate: rate, samples: 1152}
	switch {
	case layer == 1:
		f.size, f.samples = (12*bitrate/rate+padding)*4, 384
	case layer == 3 && family == 2:
		f.size, f.samples = 72*bitrate/rate+padding, 576
	}
	return f
}

// declaredSize returns the size of the sound written by the encoder in the
// first frame, or 0.
func declaredSize(b []byte) int64 {
	b = b[:min(len(b), 200)]
	i := bytes.Index(b, []byte("Xing"))
	if i < 0 {
		i = bytes.Index(b, []byte("Info"))
	}
	if i < 0 || len(b) < i+16 {
		return 0
	}
	flags := binary.BigEndian.Uint32(b[i+4:])
	if flags&2 == 0 {
		return 0
	}
	at := i + 8
	if flags&1 != 0 {
		at += 4
	}
	return int64(binary.BigEndian.Uint32(b[at:]))
}

const problemCrate = "Auto - Problems"

func problemCrates(found map[string][]badTrack) []folder {
	out := []folder{{crate: problemCrate}}
	seen := map[*track]bool{}
	for _, k := range problemKinds {
		sub := folder{crate: problemCrate + "%%" + k.name}
		for _, b := range found[k.id] {
			sub.tracks = append(sub.tracks, b.path)
			if !seen[b.track] {
				seen[b.track] = true
				out[0].tracks = append(out[0].tracks, b.path)
			}
		}
		if len(sub.tracks) > 0 {
			out = append(out, sub)
		}
	}
	return out
}
