package music

import (
	"bytes"
	"reflect"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestReadTags(t *testing.T) {
	picture := fixture.Frame(3, "APIC", make([]byte, 300<<10))
	serato := fixture.Frame(3, "GEOB", []byte("\x00application/octet-stream\x00\x00Serato Autotags\x00\x01\x0191.50\x00-3.2\x00"))
	bad24 := append([]byte("COMM\x00\x00\x00\xc8\x00\x00"), make([]byte, 200)...) // size written the 2.3 way
	bad24plain := append([]byte("COMM\x00\x00\x01\x10\x00\x00"), bytes.Repeat([]byte("x"), 272)...)
	for name, c := range map[string]struct {
		data []byte
		want tags
	}{
		"v2.3 after a picture": {fixture.ID3(3, picture, fixture.Frame(3, "TIT2", []byte("\x01\xff\xfeA\x00\xe9\x00")), fixture.Frame(3, "TPE1", fixture.Text("Alaine")),
			fixture.Frame(3, "TBPM", fixture.Text("87")), fixture.Frame(3, "TKEY", fixture.Text("Em"))), tags{Title: "Aé", Artist: "Alaine", BPM: 87, Key: "9A"}},
		"v2.4":           {fixture.ID3(4, fixture.Frame(4, "TBPM", []byte("\x0383,56\x00")), fixture.Frame(4, "TKEY", fixture.Text("F#m"))), tags{BPM: 83.56, Key: "11A"}},
		"v2.4 bad size":  {fixture.ID3(4, bad24, fixture.Frame(4, "TBPM", fixture.Text("90"))), tags{BPM: 90}},
		"v2.4 bad size2": {fixture.ID3(4, bad24plain, fixture.Frame(4, "TBPM", fixture.Text("90"))), tags{BPM: 90}},
		"v2.2":           {fixture.ID3(2, []byte("TBP\x00\x00\x03\x0095")), tags{BPM: 95}},
		"Serato only":    {fixture.ID3(3, serato), tags{BPM: 91.5}},
		"zero BPM":       {fixture.ID3(3, fixture.Frame(3, "TBPM", fixture.Text("0"))), tags{}},
		"no tag":         {[]byte("\xff\xfb music data here"), tags{}},
		"empty":          {nil, tags{}},
		"cut":            {fixture.ID3(3, fixture.Frame(3, "TBPM", fixture.Text("87")))[:22], tags{}},
	} {
		got, err := parseID3(bytes.NewReader(c.data))
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, %v, want %+v", name, got, err, c.want)
		}
	}
}

func TestCamelot(t *testing.T) {
	for in, want := range map[string]string{
		"Am": "8A", "C": "8B", "F#m": "11A", "Gbm": "11A", "Ebm": "2A", "D#m": "2A", "Bb": "6B", "G#m": "1A", "B": "1B",
		"8A": "8A", "12b": "12B", "1m": "8A", "1d": "8B", "Amin": "8A", "C major": "8B", "": "", "o": "", "13A": "", "xyz": "",
	} {
		if got := Camelot(in); got != want {
			t.Errorf("camelot(%q) = %q, want %q", in, got, want)
		}
	}
	for pair, want := range map[string]bool{"8A 8A": true, "8A 9A": true, "12A 1A": true, "8A 8B": true, "8A 9B": false, "8A 10A": false} {
		a, b, _ := strings.Cut(pair, " ")
		if compatible(a, b) != want {
			t.Errorf("compatible(%s) != %v", pair, want)
		}
	}
	if compatible("", "") {
		t.Error("unknown keys are not compatible")
	}
}
