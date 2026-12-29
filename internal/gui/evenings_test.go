package gui

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

func TestEvenings(t *testing.T) {
	root, data := liveMusic(t), t.TempDir()
	in := func(name string) string {
		return disk.Track(disk.Of(root), filepath.Join(root, name))
	}
	h := newHistory(t, data)
	h.run(`INSERT INTO history_session VALUES (1, 1000, 2000), (2, 3000, 4000), (3, 5000, 6000)`)
	first, second := time.Now().AddDate(0, 0, -30), time.Now().AddDate(0, 0, -2)
	h.play(1, 1, 1, first, in("D.mp3"), "Artist", "D", 0, "")
	h.play(2, 1, 1, first.Add(3*time.Minute), in("A.mp3"), "Artist", "A", 0, "")
	h.play(3, 2, 1, second, in("B.mp3"), "Artist", "B", 0, "")
	h.play(4, 2, 1, second.Add(3*time.Minute), "Gone/X.mp3", "", "", 95, "Am")
	h.play(5, 2, 1, second.Add(6*time.Minute), "Old folder/A.mp3", "", "", 0, "") // moved
	h.play(6, 2, 1, second.Add(9*time.Minute), in("C.mp3"), "Artist", "C", 0, "") // only tried
	h.play(7, 2, 1, second.Add(9*time.Minute+10*time.Second), in("B.mp3"), "Artist", "B", 0, "")
	h.play(8, 3, 1, second.Add(time.Hour), in("C.mp3"), "Artist", "C", 0, "") // nothing was played
	h.run(`UPDATE history_entry SET played = 0 WHERE id = 8`)
	h.alone()

	g, srv := startGUI(t, t.TempDir())
	g.library = func() (serato.Library, error) { return serato.Library{Database: data}, nil }
	long := string(append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("B"))), fixture.MP3(250)...)) // 6.5 seconds
	fixture.Put(t, filepath.Join(root, "B.mp3"), long)
	req := request{Source: root, Evening: 2}
	post(t, srv, "/api/index?token=secret", req, nil)
	for _, open := range []error{nil, errors.New("open")} {
		g.checkClosed = func() error { return open }
		var list struct{ Rows []eveningRow }
		if code := post(t, srv, "/api/evenings?token=secret", req, &list); code != 200 {
			t.Fatal(code)
		}
		if len(list.Rows) != 2 || list.Rows[0].ID != 2 || list.Rows[0].Tracks != 4 || list.Rows[0].Start != second.Unix() ||
			list.Rows[1].ID != 1 || list.Rows[1].Tracks != 2 || list.Rows[1].End < first.Add(3*time.Minute).Unix() {
			t.Errorf("%+v", list.Rows)
		}
		var evening struct{ Rows []playedRow }
		if code := post(t, srv, "/api/evening?token=secret", req, &evening); code != 200 {
			t.Fatal(code)
		}
		var got []string
		for _, r := range evening.Rows {
			got = append(got, fmt.Sprint(r.Title, r.Here, r.Seconds))
		}
		if s := strings.Join(got, " "); s != "Btrue 180 Xfalse 180 Atrue 180 Ctrue 10 Btrue 3050" {
			t.Error(s)
		} else if x := evening.Rows[1]; x.BPM != 95 || x.Key != "8A" || evening.Rows[2].Path != in("A.mp3") || evening.Rows[0].Length != 7 || x.Length != 0 {
			t.Errorf("%+v", evening.Rows)
		}
	}
	g.library = func() (serato.Library, error) { return serato.Library{Database: t.TempDir()}, nil }
	if post(t, srv, "/api/evenings?token=secret", req, nil) == 200 {
		t.Error("no database")
	}
}
