package music

import (
	"bytes"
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

	"riddim-crate/internal/serato"
)

// The kinds of problems, the most serious first.
var ProblemKinds = []struct{ ID, Name string }{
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
	Kind, text string
}

type badTrack struct {
	*Track
	Text string
}

// Problems checks all the tracks. Files are only read, and only in part: a
// small defect between the parts that are read is not noticed.
func (x *Index) Problems(p *Progress) map[string][]badTrack {
	drive := filepath.VolumeName(x.Source) + string(filepath.Separator)
	var todo []*Track
	for _, t := range x.Tracks {
		if !t.Checked {
			todo = append(todo, t)
		}
	}
	p.Done.Store(0)
	p.Total.Store(int64(len(todo)))
	jobs := make(chan *Track)
	var wg sync.WaitGroup
	for range min(8, runtime.NumCPU()) {
		wg.Go(func() {
			for t := range jobs {
				t.Sound = checkSound(drive+filepath.FromSlash(t.Path), t.Size)
				t.Checked = true
				p.Done.Add(1)
			}
		})
	}
	for _, t := range todo {
		jobs <- t
	}
	close(jobs)
	wg.Wait()

	out := map[string][]badTrack{}
	for _, t := range x.Tracks {
		list := namingProblems(drive, t)
		if t.Sound.Kind != "" {
			list = append(list, t.Sound)
		}
		for _, pr := range list {
			out[pr.Kind] = append(out[pr.Kind], badTrack{t, pr.text})
		}
	}
	for _, list := range out {
		sort.Slice(list, func(i, j int) bool { return list[i].Path < list[j].Path })
	}
	return out
}

var shortName = regexp.MustCompile(`^[^.]{1,6}~\d+$`)

func namingProblems(drive string, t *Track) []problem {
	var out []problem
	// 260 characters, as Windows counts them, is the limit of many programs
	if n := len(utf16.Encode([]rune(drive + t.Path))); n >= 260 {
		out = append(out, problem{"path", fmt.Sprintf("%d characters, many programs stop at 259", n)})
	}
	if base := path.Base(t.Path); shortName.MatchString(strings.TrimSuffix(base, path.Ext(base))) {
		out = append(out, problem{"name", "the full name was lost"})
	}
	if t.Read {
		switch {
		case t.noTitle && t.Artist == "":
			out = append(out, problem{"tags", "no title, no artist"})
		case t.noTitle:
			out = append(out, problem{"tags", "no title"})
		case t.Artist == "":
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
		return problem{"broken", fmt.Sprintf("cannot be opened: %s", ErrText(err))}
	}
	defer f.Close()
	pr, err := checkReader(f, size, strings.ToLower(filepath.Ext(file)))
	if err != nil {
		return problem{"broken", fmt.Sprintf("cannot be read: %s", ErrText(err))}
	}
	return pr
}

// ErrText leaves out the path, which is already shown.
func ErrText(err error) string {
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

const problemCrate = "Auto - Problems"

func ProblemCrates(found map[string][]badTrack) []serato.Folder {
	out := []serato.Folder{{Crate: problemCrate}}
	seen := map[*Track]bool{}
	for _, k := range ProblemKinds {
		sub := serato.Folder{Crate: problemCrate + "%%" + k.Name}
		for _, b := range found[k.ID] {
			sub.Tracks = append(sub.Tracks, b.Path)
			if !seen[b.Track] {
				seen[b.Track] = true
				out[0].Tracks = append(out[0].Tracks, b.Path)
			}
		}
		if len(sub.Tracks) > 0 {
			out = append(out, sub)
		}
	}
	return out
}
