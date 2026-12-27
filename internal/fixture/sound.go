package fixture

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func Markers(cues ...byte) []byte {
	raw := []byte("\x01\x01COLOR\x00\x00\x00\x00\x04\x00\xff\xff\xff")
	for i, c := range cues {
		raw = append(raw, "CUE\x00\x00\x00\x00\x0d\x00"...)
		raw = append(raw, byte(i), 0, 0, c, 0, 0, 0xcc, 0, 0, 0, 0, 0)
	}
	raw = append(raw, "BPMLOCK\x00\x00\x00\x00\x01\x00\x00"...)
	coded := base64.RawStdEncoding.EncodeToString(raw)
	return Frame(3, "GEOB", []byte("\x00application/octet-stream\x00\x00Serato Markers2\x00\x01\x01"+coded[:40]+"\n"+coded[40:]+"\x00\x00\x00"))
}

func Sound(seed uint64, n int) []byte {
	r := rand.New(rand.NewPCG(seed, 0))
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// CopiesOf makes a music folder with copies, and the function that gives the
// path of a file as in the crates.
func CopiesOf(t *testing.T) (string, func(string) string) {
	root := t.TempDir()
	song := func(title string, n int) string {
		return string(append(ID3(3, Frame(3, "TIT2", Text(title)), Frame(3, "TPE1", Text("X"))), MP3(n)...))
	}
	Put(t, filepath.Join(root, "A", "one.mp3"), song("One", 500))
	Put(t, filepath.Join(root, "B", "one.mp3"), song("One", 500))
	Put(t, filepath.Join(root, "C", "one.mp3"), song("One again", 500))
	Put(t, filepath.Join(root, "A", "two.mp3"), song("One", 700)) // same title, other recording
	Put(t, filepath.Join(root, "A", "alone.mp3"), song("Alone", 900))
	// a copy that differs where the fingerprint does not look
	long := []byte(song("Long", 2000))
	Put(t, filepath.Join(root, "A", "long.mp3"), string(long))
	long[len(long)/3] ^= 1
	Put(t, filepath.Join(root, "B", "long.mp3"), string(long))
	return root, func(name string) string {
		return filepath.ToSlash(strings.TrimPrefix(filepath.Join(root, name), filepath.VolumeName(root)+`\`))
	}
}

func Frame(version byte, id string, body []byte) []byte {
	n := len(body)
	b := []byte(id)
	if version == 4 {
		b = append(b, byte(n>>21&0x7f), byte(n>>14&0x7f), byte(n>>7&0x7f), byte(n&0x7f))
	} else {
		b = binary.BigEndian.AppendUint32(b, uint32(n))
	}
	return append(append(b, 0, 0), body...)
}

func ID3(version byte, frames ...[]byte) []byte {
	body := append(bytes.Join(frames, nil), make([]byte, 50)...)
	n := len(body)
	head := []byte{'I', 'D', '3', version, 0, 0, byte(n >> 21 & 0x7f), byte(n >> 14 & 0x7f), byte(n >> 7 & 0x7f), byte(n & 0x7f)}
	return append(head, body...)
}

func Text(s string) []byte { return append([]byte{0}, s...) }

func WriteTrack(t *testing.T, file, title, bpm, key string) {
	t.Helper()
	frames := [][]byte{Frame(3, "TIT2", Text(title))}
	if bpm != "" {
		frames = append(frames, Frame(3, "TBPM", Text(bpm)))
	}
	if key != "" {
		frames = append(frames, Frame(3, "TKEY", Text(key)))
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, ID3(3, frames...), 0o644); err != nil {
		t.Fatal(err)
	}
}

// MP3 returns n frames of 128 kbit/s, the first with the size of the sound.
func MP3(n int) []byte {
	const size = 417
	var b []byte
	for range n {
		f := make([]byte, size)
		copy(f, "\xff\xfb\x90\x00")
		for i := 4; i < size; i++ {
			f[i] = byte(i%200) + 1
		}
		b = append(b, f...)
	}
	info := append([]byte("Info\x00\x00\x00\x03"), 0, 0, 0, byte(n))
	copy(b[36:], binary.BigEndian.AppendUint32(info, uint32(len(b))))
	return b
}
