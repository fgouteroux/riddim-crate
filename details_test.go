package main

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestSoundLength(t *testing.T) {
	check := func(name string, b []byte, seconds float64, kbps int) {
		t.Helper()
		s, k := soundLength(bytes.NewReader(b), findAudio(bytes.NewReader(b), int64(len(b))))
		if math.Abs(s-seconds) > 0.1 || k != kbps {
			t.Errorf("%s: %.2f s, %d kbit/s", name, s, k)
		}
	}
	frameTime := 1152.0 / 44100
	b := mp3(200)
	check("declared", b, 200*frameTime, 128)
	check("with a tag", append(id3(3, frame(3, "TIT2", text("A"))), b...), 200*frameTime, 128)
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
		s, k := m4aLength(bytes.NewReader(c.file), int64(len(c.file)))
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
		put(t, name, string(b))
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
	put(t, x, "some text, one")
	put(t, y, "some text, two")
	if sum(x) == "" || sum(x) == sum(y) {
		t.Error("two broken files are taken for the same")
	}
}

func TestGUICopyDetails(t *testing.T) {
	root, in := copiesOf(t)
	_, srv := startGUI(t, t.TempDir())
	var d struct{ Same [][]copyRow }
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, &d); code != 200 || len(d.Same) != 2 {
		t.Fatalf("%d %+v", code, d)
	}
	best := 0
	for _, g := range d.Same {
		for _, c := range g {
			if c.Best {
				best++
			}
		}
	}
	if best != 2 {
		t.Errorf("%d copies to keep in 2 groups", best)
	}
	var r struct{ Rows []detailRow }
	req := request{Source: root, Tracks: []string{in("A/one.mp3"), in("A/two.mp3")}}
	if code := post(t, srv, "/api/copy-details?token=secret", req, &r); code != 200 || len(r.Rows) != 2 || r.Rows[0].Seconds <= 0 || r.Rows[0].Kbps <= 0 {
		t.Errorf("%d %+v", code, r)
	}
	for _, c := range []struct {
		names []string
		same  bool
	}{{[]string{"A/one.mp3", "B/one.mp3", "C/one.mp3"}, true}, {[]string{"A/long.mp3", "B/long.mp3"}, false}, {[]string{"A/one.mp3", "A/two.mp3"}, false}} {
		var got struct{ Same bool }
		req.Tracks = nil
		for _, n := range c.names {
			req.Tracks = append(req.Tracks, in(n))
		}
		if code := post(t, srv, "/api/compare-copies?token=secret", req, &got); code != 200 || got.Same != c.same {
			t.Errorf("%v: %d %v", c.names, code, got.Same)
		}
	}
	req.Tracks = []string{"Windows/notepad.exe", in("A/one.mp3")}
	if post(t, srv, "/api/compare-copies?token=secret", req, nil) == 200 || post(t, srv, "/api/copy-details?token=secret", req, nil) == 200 {
		t.Error("a file outside the music was read")
	}
}
