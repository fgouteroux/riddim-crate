package music

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestSoundLength(t *testing.T) {
	check := func(name string, b []byte, seconds float64, kbps int) {
		t.Helper()
		s, k := SoundLength(bytes.NewReader(b), findAudio(bytes.NewReader(b), int64(len(b))))
		if math.Abs(s-seconds) > 0.1 || k != kbps {
			t.Errorf("%s: %.2f s, %d kbit/s", name, s, k)
		}
	}
	frameTime := 1152.0 / 44100
	b := fixture.MP3(200)
	check("declared", b, 200*frameTime, 128)
	check("with a tag", append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("A"))), b...), 200*frameTime, 128)
	// half as many frames of the same size in bytes is twice the bitrate
	binary.BigEndian.PutUint32(b[44:], 100)
	check("variable", b, 100*frameTime, 255)
	// a count that cannot be right
	binary.BigEndian.PutUint32(b[44:], 3)
	check("wrong count", b, 200*frameTime, 128)
	copy(b[36:], "none")
	check("constant", b, 200*frameTime, 128)
	check("not a sound", []byte("hello"), 0, 0)
	check("empty", nil, 0, 0)
}

func TestM4ALength(t *testing.T) {
	box := func(name string, body []byte) []byte {
		return append(append(binary.BigEndian.AppendUint32(nil, uint32(8+len(body))), name...), body...)
	}
	mvhd := make([]byte, 100)
	binary.BigEndian.PutUint32(mvhd[12:], 1000)
	binary.BigEndian.PutUint32(mvhd[16:], 10_000)
	long := make([]byte, 112)
	long[0] = 1
	binary.BigEndian.PutUint32(long[20:], 1000)
	binary.BigEndian.PutUint64(long[24:], 10_000)
	sound := box("mdat", make([]byte, 160_000))
	for name, c := range map[string]struct {
		file []byte
		want float64
	}{
		"sound last":  {bytes.Join([][]byte{box("ftyp", []byte("M4A ")), box("moov", append(box("mvhd", mvhd), box("trak", box("tkhd", make([]byte, 40)))...)), sound}, nil), 10},
		"sound first": {append(bytes.Clone(sound), box("moov", box("mvhd", long))...), 10},
		"cut":         {sound[:1000], 0},
		"no sound":    {box("moov", box("mvhd", mvhd)), 0},
		"other":       {[]byte("hello, not an m4a file"), 0},
		"empty":       {nil, 0},
	} {
		s, k := M4aLength(bytes.NewReader(c.file), int64(len(c.file)))
		if s != c.want || (k == 128) != (c.want > 0) {
			t.Errorf("%s: %v s, %d kbit/s", name, s, k)
		}
	}
}

func TestM4ASameSound(t *testing.T) {
	box := func(name string, body ...byte) []byte {
		return append(append(binary.BigEndian.AppendUint32(nil, uint32(8+len(body))), name...), body...)
	}
	file := func(table, tag, sound byte) string {
		trak := box("trak", box("mdia", box("minf", box("stbl", table)...)...)...)
		b := append(box("moov", append(trak, box("udta", tag)...)...), box("mdat", bytes.Repeat([]byte{sound}, 5000)...)...)
		name := filepath.Join(t.TempDir(), "a.m4a")
		fixture.Put(t, name, string(b))
		return name
	}
	sum := func(name string) string {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		return soundSum(name, audio{size: info.Size()}, make([]byte, 1<<16))
	}
	want := sum(file(1, 1, 1))
	if want == "" || sum(file(1, 2, 1)) != want {
		t.Error("other tags are taken for another sound")
	}
	if sum(file(1, 1, 2)) == want || sum(file(2, 1, 1)) == want {
		t.Error("another sound is not seen")
	}
	// not a real M4A: the whole file counts
	x, y := filepath.Join(t.TempDir(), "x.m4a"), filepath.Join(t.TempDir(), "y.m4a")
	fixture.Put(t, x, "some text, one")
	fixture.Put(t, y, "some text, two")
	if sum(x) == "" || sum(x) == sum(y) {
		t.Error("two broken files are taken for the same")
	}
}
