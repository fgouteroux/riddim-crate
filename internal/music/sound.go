package music

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// audio is the part of a file that holds the sound, without the tags: two
// copies of a recording keep the same sound when their tags are edited.
type audio struct {
	start, size int64
	print       string // fingerprint, computed only when needed
	Whole       string // sum of the whole sound, computed only when needed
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

// audioOf opens an MP3 once for its tags, its sound and its bitrate.
func audioOf(file string, size int64) (tags, audio, int, error) {
	f, err := os.Open(file)
	if err != nil {
		return tags{}, audio{}, 0, err
	}
	defer f.Close()
	// most tags fit in the first block, which is then read only once
	head := make([]byte, 16<<10)
	n, err := f.ReadAt(head, 0)
	if err != nil && err != io.EOF {
		return tags{}, audio{}, 0, err
	}
	r := &headReader{bytes.NewReader(head[:n]), int64(n), f}
	t, err := parseID3(r)
	a := findAudio(r, size)
	_, kbps := soundLength(r, a, 8<<10)
	if kbps == 0 { // the sound starts further
		_, kbps = SoundLength(r, a)
	}
	return t, a, kbps, err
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

func soundSum(file string, a audio, buf []byte) string {
	f, err := os.Open(file)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	parts := []audio{a}
	if strings.EqualFold(filepath.Ext(file), ".m4a") {
		if p := m4aSound(f, a.size); p != nil {
			parts = p
		}
	}
	for _, a := range parts {
		n, err := io.CopyBuffer(h, struct{ io.Reader }{io.NewSectionReader(f, a.start, a.size)}, buf)
		if err != nil || n != a.size {
			return ""
		}
	}
	return string(h.Sum(nil))
}

// frame3 is what the header of an MP3 frame tells.
type frame3 struct {
	size    int // in bytes
	bitrate int // in bit/s
	rate    int // samples per second
	samples int // in the frame
}

// SoundLength returns the length of an MP3 in seconds, and its mean bitrate in
// kbit/s, from its first frame. Both are 0 if they are unknown.
func SoundLength(r io.ReaderAt, a audio) (float64, int) { return soundLength(r, a, blockSize) }

func soundLength(r io.ReaderAt, a audio, block int64) (float64, int) {
	b := make([]byte, min(a.size, block))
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
			// a few bytes besides the sound do not make 320 a 323
			if usual := float64(f.bitrate) / 1000; math.Abs(kbps-usual) <= usual/50 {
				kbps = usual
			}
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

// M4aLength returns the length of an M4A in seconds, and its mean bitrate in
// kbit/s. Both are 0 if they are unknown.
func M4aLength(r io.ReaderAt, size int64) (float64, int) {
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
