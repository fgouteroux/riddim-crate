package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
)

func TestSetCommands(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	song := func(dir, artist, title string, bpm int) {
		f := [][]byte{fixture.Frame(3, "TIT2", fixture.Text(title)), fixture.Frame(3, "TPE1", fixture.Text(artist)), fixture.Frame(3, "TKEY", fixture.Text("Am"))}
		if bpm > 0 {
			f = append(f, fixture.Frame(3, "TBPM", fixture.Text(fmt.Sprint(bpm))))
		}
		fixture.Put(t, filepath.Join(root, dir, title+".mp3"), string(append(fixture.ID3(3, f...), fixture.MP3(3000)...)))
	}
	for i := range 12 {
		song("Reggae", fmt.Sprintf("Artist %d", i), fmt.Sprintf("Song %d", i), 85+i%4)
	}
	fixture.Put(t, filepath.Join(root, "Reggae", "\u00c9t\u00e9", "D\u00e9j\u00e0 $vu's.mp3"), string(append(fixture.ID3(3, fixture.Frame(3, "TBPM", fixture.Text("88"))), fixture.MP3(3000)...)))
	song("Pop", "Someone", "Far away", 140)
	song("Pop", "Someone", "Unknown", 0)

	run := func(answer any, args ...string) error {
		var b bytes.Buffer
		err := setCommand(append(args, "-out", out, root), &b) // never the real library
		if err == nil {
			for _, c := range b.Bytes() {
				if c >= 0x80 {
					t.Fatalf("%q: a special character was written", args)
				}
			}
			if err := json.Unmarshal(b.Bytes(), answer); err != nil {
				t.Fatal(err)
			}
		}
		return err
	}
	var f struct{ Found []found }
	if err := run(&f, "-find", "song", "-find", "d\u00e9j\u00e0", "-find", "far", "-find", "unknown", "-find", "nothing"); err != nil {
		t.Fatal(err)
	}
	if len(f.Found) != 5 || f.Found[0].Total != 12 || len(f.Found[1].Tracks) != 1 || f.Found[1].Tracks[0].Title != "D\u00e9j\u00e0 $vu's" || f.Found[1].Tracks[0].Folder != "Reggae/\u00c9t\u00e9" ||
		f.Found[2].Tracks[0].Folder != "Pop" || f.Found[4].Total != 0 {
		t.Fatalf("%+v", f)
	}
	songs, far, unknown := f.Found[0].Tracks, f.Found[2].Tracks[0], f.Found[3].Tracks[0]
	accent := f.Found[1].Tracks[0]

	type answer struct {
		Asked, Count   int
		Missed, Tracks []foundTrack
	}
	var s answer
	ids := strings.Join([]string{songs[0].ID, accent.ID, far.ID}, ",")
	if err := run(&s, "-set", ids, "-minutes", "18", "-prefer", songs[5].ID, "-in", "reggae"); err != nil {
		t.Fatal(err)
	}
	if s.Asked != 6 || s.Count != 6 || len(s.Missed) != 1 || s.Missed[0].ID != far.ID || s.Tracks[0].ID != songs[0].ID || s.Tracks[0].Why != "first" {
		t.Fatalf("%+v", s)
	}
	why := map[string]string{}
	var order []string
	for _, r := range s.Tracks {
		why[r.ID] = r.Why
		order = append(order, r.ID)
	}
	if why[accent.ID] != "wanted" || why[songs[5].ID] != "preferred" {
		t.Errorf("%v", why)
	}
	if files, _ := os.ReadDir(out); len(files) > 0 {
		t.Error("a set was written before it was saved")
	}

	// the tracks are saved in the order that is given, in test mode
	slices.Reverse(order)
	var r struct {
		Saved bool
		Crate string
		Count int
	}
	file := filepath.Join(out, music.SetCrate+"%%Friday.crate")
	save := []string{"-save-set", "Friday", "-tracks", strings.Join(order, ","), "-out", out}
	if err := run(&r, append(save, "-dry-run")...); err != nil || r.Saved || r.Count != 6 {
		t.Errorf("%+v, %v", r, err)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("the dry run wrote a crate")
	}
	if err := run(&r, save...); err != nil || !r.Saved || r.Crate != music.SetCrate+" > Friday" {
		t.Fatalf("%+v, %v", r, err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	paths, _ := serato.CratePaths(data)
	var saved []string
	for _, p := range paths {
		saved = append(saved, trackID(&music.Track{Path: p}))
	}
	if !slices.Equal(saved, order) {
		t.Errorf("saved %v, want %v", saved, order)
	}
	var like struct{ Alike []music.Alike }
	if err := run(&like, "-set", ids, "-minutes", "18", "-prefer", songs[5].ID, "-in", "reggae"); err != nil || len(like.Alike) != 1 || like.Alike[0] != (music.Alike{Name: "Friday", Same: 6, Total: 6}) {
		t.Errorf("%+v, %v", like, err)
	}
	if err := run(&like, append(save, "-dry-run")...); err != nil || len(like.Alike) != 1 {
		t.Errorf("%+v, %v", like, err)
	}

	// the lists
	song("Reggae/Old Copies", "Artist 3", "Song 3 (Clean)", 88)
	song("Stalag Riddim", "Artist 20", "On stalag", 90)
	var l listed
	list := func(want int, contains string, args ...string) {
		t.Helper()
		l = listed{}
		if err := run(&l, args...); err != nil || l.Total != want || contains != "" && !strings.Contains(strings.Join(l.Lines, "\n"), contains) {
			t.Errorf("%q: %+v, %v", args, l, err)
		}
	}
	list(3, "14 | Reggae", "-folders", ".")
	list(1, "1 | Reggae/Old Copies", "-folders", "copies reggae")
	list(0, "", "-folders", "zouk")
	list(12, " | Artist 3 | Song 3 (Clean) | 88 | 8A | original", "-list", "reggae") // no artist: not for a set
	list(13, "On stalag", "-list", "Reggae", "-list", "Stalag Riddim")
	list(1, "Song 3 (Clean)", "-list", "Reggae", "-lyrics", "clean")
	list(1, "On stalag", "-list-riddim", "stalag")
	list(0, "", "-list-riddim", "stalag", "-in", "Pop")
	list(12, "", "-list", "Reggae", "-from", "11")
	if len(l.Lines) != 2 || l.Next != 0 {
		t.Errorf("%+v", l)
	}
	list(14, "Far away", "-list", ".")
	for i := range mostListed {
		song("Many", fmt.Sprintf("Singer %d", i), fmt.Sprintf("Tune %d", i), 90)
	}
	if list(mostListed+14, "", "-list", "."); len(l.Lines) != mostListed || l.Next != mostListed+1 {
		t.Errorf("%d lines, next %d", len(l.Lines), l.Next)
	}

	one := songs[0].ID
	for args, want := range map[string]string{
		"-set|" + unknown.ID:                                      "no BPM",
		"-set|0123456789":                                         "no track has the id",
		"-set|":                                                   "at least one",
		"-set|" + strings.Repeat(one+",", 10):                     "at most",
		"-set|" + one + "|-in|Nowhere":                            "no music in this folder",
		"-set|" + one + "|-in|Reg":                                "no music in this folder",
		"-set|" + one + "|-tempo|fast":                            "-tempo is",
		"-set|" + one + "|-each|NaN":                              "-each from",
		"-set|" + one + "|-without|zouk":                          "unknown version",
		"-set|" + one + "|-update":                                "unknown option",
		"-set|" + one + "|-find|a":                                "only one of",
		"-list|Nowhere":                                           "no music in this folder",
		"-list|Reggae|-from|0":                                    "-from starts",
		"-save-set|A":                                             "-tracks",
		"-save-set| |-tracks|" + one:                              "a name",
		"-save-set|A|-dry-run|-tracks|1," + one:                   "no track has the id",
		"-save-set|A|-out|" + out + "|-tracks|" + one + "," + one: "twice",
	} {
		if err := run(&s, strings.Split(args, "|")...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

func TestIsSetCommand(t *testing.T) {
	for args, want := range map[string]bool{"-find|x": true, "--set=1": true, `E:\M|-save-set|A`: true, `E:\set`: false, "set": false, "-update|E:\\M": false, "": false} {
		if got := isSetCommand(strings.Split(args, "|")); got != want {
			t.Errorf("%s: %v", args, got)
		}
	}
}
