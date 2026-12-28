package music

import (
	"slices"
	"testing"
)

func TestRekordboxMarks(t *testing.T) {
	cue := []byte("\x00\x02\x00\x01\xe2\x40\x00\x10\x20\x30\x00\x00Drop \xc3\xa9\x00")
	loop := []byte("\x00\x00\x00\x00\x03\xe8\x00\x00\x0b\xbb\xff\xff\xff\xff\x00\x27\xaa\xe1\x00\x00\x00")
	var marks []mark
	for _, e := range []struct {
		kind string
		data []byte
	}{{"CUE", cue}, {"LOOP", loop}, {"CUE", cue}} {
		m, ok := parseMark(e.kind, e.data)
		if !ok {
			t.Fatalf("%s refused", e.kind)
		}
		marks = append(marks, m)
	}
	got := rbMarks(marks) // the second cue of a slot is left out
	want := []rbMark{{"Drop é", 0, "123.456", "", 2, 0x10, 0x20, 0x30}, {"", 4, "1.000", "3.003", -1, 0x27, 0xaa, 0xe1}}
	if !slices.Equal(got, want) {
		t.Errorf("%+v", got)
	}
	for _, bad := range [][]byte{nil, cue[:11], []byte("\x00\x00\xff\xff\xff\xff\x00\x00\x00\x00\x00\x00\x00")} {
		if _, ok := parseMark("CUE", bad); ok {
			t.Errorf("%q accepted", bad)
		}
	}
	if _, ok := parseMark("LOOP", make([]byte, 21)); ok {
		t.Error("empty loop accepted")
	}
}

func TestLocation(t *testing.T) {
	for _, c := range [][3]string{
		{"E:", "My music/a:b#1.mp3", "file://localhost/E:/My%20music/a%3Ab%231.mp3"},
		{"/", "Users/me/é.mp3", "file://localhost/Users/me/%C3%A9.mp3"},
		{"/Volumes/My disk", "Dub/a.mp3", "file://localhost/Volumes/My%20disk/Dub/a.mp3"},
	} {
		if got := rbLocation(c[0], c[1]); got != c[2] {
			t.Errorf("%s, %s: %s", c[0], c[1], got)
		}
	}
}
