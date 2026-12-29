package gui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/serato"
)

func TestMostPlayed(t *testing.T) {
	root, data, out := liveMusic(t), t.TempDir(), t.TempDir()
	in := func(name string) string {
		return disk.Track(disk.Of(root), filepath.Join(root, name))
	}
	fixture.Put(t, filepath.Join(root, "A.mp3"), string(append(fixture.ID3(3, fixture.Frame(3, "TIT2", fixture.Text("A")), fixture.Frame(3, "TPE1", fixture.Text("Artist"))), fixture.MP3(500)...)))
	h := newHistory(t, data)
	h.run(`INSERT INTO history_session VALUES (1, 1000, 2000)`)
	now := time.Now()
	id := 0
	play := func(daysAgo, minute int, file, artist, title string) {
		id++
		h.play(id, 1, 1, now.AddDate(0, 0, -daysAgo).Add(time.Duration(minute-60)*time.Minute), file, artist, title, 0, "")
	}
	play(40, 0, in("D.mp3"), "Artist", "D")
	play(40, 3, in("D.mp3"), "Artist", "D")
	play(40, 6, in("D.mp3"), "Artist", "D")
	play(2, 0, in("A.mp3"), "Artist", "A")
	play(2, 3, "Elsewhere/copy of a.mp3", "Artist", "A") // a copy that was removed
	play(2, 6, in("A (Remix).mp3"), "Artist", "A (Remix)")
	play(1, 0, "Old folder/B.mp3", "", "") // moved, without tags in the history
	play(1, 3, in("B.mp3"), "Artist", "B")
	play(1, 6, "Gone/X.mp3", "Nobody", "X")
	play(1, 9, in("C.mp3"), "Artist", "C")
	h.run(fmt.Sprintf(`UPDATE history_entry SET end_time = start_time + 10 WHERE id = %d`, id)) // only tried
	play(1, 12, in("C.mp3"), "Artist", "C")
	h.run(fmt.Sprintf(`UPDATE history_entry SET played = 0 WHERE id = %d`, id))

	g, srv := startGUI(t, out)
	g.library = func() (serato.Library, error) { return serato.Library{Database: data}, nil }
	g.checkClosed = func() error { return nil }
	req := request{Source: root, Count: 1}
	if post(t, srv, "/api/top?token=secret", req, nil) == 200 {
		t.Error("the music was not read")
	}
	post(t, srv, "/api/index?token=secret", req, nil)

	files := func() string {
		list, _ := os.ReadDir(data)
		return fmt.Sprint(list)
	}
	before := files()
	top := func(days, least int) (string, topList) {
		t.Helper()
		var l topList
		req.Days, req.Count = days, least
		if code := post(t, srv, "/api/top?token=secret", req, &l); code != 200 {
			t.Fatal(code)
		}
		var s []string
		for _, r := range l.Rows {
			s = append(s, fmt.Sprint(r.Title, r.Plays))
		}
		return strings.Join(s, " "), l
	}
	got, l := top(0, 1)
	if got != "D3 B2 A2 A (Remix)1" || l.Missing != 1 || l.Total != 4 || l.Rows[2].Path != in("A.mp3") || time.Unix(l.Since, 0).After(now.AddDate(0, 0, -39)) {
		t.Errorf("%s %+v", got, l)
	}
	if got, _ := top(30, 2); got != "B2 A2" {
		t.Error(got)
	}
	if got, l := top(0, 9); got != "" || l.Rows == nil {
		t.Error(got)
	}
	h.alone()
	before = files()
	if got, _ := top(30, 2); got != "B2 A2" {
		t.Error("closed by Serato:", got)
	}
	if after := files(); after != before {
		t.Errorf("files next to the database: %s, then %s", before, after)
	}
	g.checkClosed = func() error { return errors.New("open") } // the same while Serato is open
	if got, _ := top(30, 1); got != "B2 A2 A (Remix)1" {
		t.Error(got)
	}

	g.checkClosed = func() error { return nil }
	req.Kind, req.Days, req.Count = "top", 30, 2
	if code := post(t, srv, "/api/save-auto?token=secret", req, nil); code != 200 {
		t.Fatal(code)
	}
	crate, err := os.ReadFile(filepath.Join(out, topCrate+".crate"))
	if err != nil {
		t.Fatal(err)
	}
	want := serato.AppendTracks(serato.NewCrate(), []string{in("B.mp3"), in("A.mp3")})
	if string(crate) != string(want) {
		t.Errorf("crate: %q", crate)
	}
	req.Count = 9
	if post(t, srv, "/api/save-auto?token=secret", req, nil) == 200 {
		t.Error("an empty crate was saved")
	}
	g.library = func() (serato.Library, error) { return serato.Library{Database: t.TempDir()}, nil }
	if post(t, srv, "/api/top?token=secret", req, nil) == 200 {
		t.Error("no database")
	}
}
