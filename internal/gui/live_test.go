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
	"riddim-crate/internal/win"
)

// history writes a small database like the one of Serato.
type history struct {
	t    *testing.T
	file string
}

func newHistory(t *testing.T, dir string) history {
	h := history{t, filepath.Join(dir, "master.sqlite")}
	h.run(`PRAGMA journal_mode = WAL`)
	h.run(`CREATE TABLE history_session (id INTEGER PRIMARY KEY, start_time INTEGER, end_time INTEGER)`)
	h.run(`CREATE TABLE history_entry (id INTEGER PRIMARY KEY, session_id INTEGER, deck TEXT, start_time INTEGER, end_time INTEGER,
		played INTEGER, portable_id TEXT, artist TEXT, name TEXT, bpm REAL, key TEXT)`)
	return h
}

func (h history) run(query string) {
	h.t.Helper()
	if _, err := win.QuerySQL(h.file, win.SQLCreate, query); err != nil {
		h.t.Fatal(query, err)
	}
}

// alone leaves the database without the files of recent changes, as when Serato
// has closed it. The SQLite of a Mac can keep them.
func (h history) alone() {
	h.t.Helper()
	h.run(`PRAGMA wal_checkpoint(TRUNCATE)`)
	for _, end := range []string{"-wal", "-shm"} {
		if err := os.Remove(h.file + end); err != nil && !errors.Is(err, os.ErrNotExist) {
			h.t.Fatal(err)
		}
	}
}

func (h history) play(id, session, deck int, at time.Time, file, artist, title string, bpm float64, key string) {
	h.t.Helper()
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	h.run(fmt.Sprintf(`UPDATE history_entry SET end_time = %d WHERE deck = '%d' AND end_time = -1`, at.Unix(), deck))
	h.run(fmt.Sprintf(`INSERT INTO history_entry VALUES (%d, %d, '%d', %d, -1, 1, %s, %s, %s, %f, %s)`,
		id, session, deck, at.Unix(), q(file), q(artist), q(title), bpm, q(key)))
}

func TestHistory(t *testing.T) {
	dir, now := t.TempDir(), time.Now()
	h := newHistory(t, dir)
	if rows, err := readHistory(dir, now); err != nil || len(rows) != 0 {
		t.Fatal("empty:", rows, err)
	}
	h.run(`INSERT INTO history_session VALUES (1, 1000, 2000), (2, 3000, -1)`)
	h.play(1, 1, 1, now, "Music/old.mp3", "Old", "Evening", 90, "Am")
	h.play(2, 2, 1, now, "Music/a.mp3", "Été", "L'eau", 92.5, "C#m")
	h.play(3, 2, 2, now, "Music/b.mp3", "", "", 0, "")
	h.play(4, 2, 1, now, "Music/c.mp3", "C", "C", 93, "Eb")
	rows, err := readHistory(dir, now)
	if err != nil || len(rows) != 3 {
		t.Fatal(rows, err)
	}
	if a := rows[2]; !a.Ended || a.Deck != 1 || !a.Played || a.track.Artist != "Été" || a.track.Title != "L'eau" || a.track.BPM != 92.5 || a.track.Key != "12A" || a.Start != now.Unix() {
		t.Errorf("%+v %+v", a, a.track)
	}
	if b := rows[1]; b.Ended || b.Deck != 2 || b.track.BPM != 0 {
		t.Errorf("%+v", b)
	}
	if rows, _ := readHistory(dir, now.Add(13*time.Hour)); len(rows) != 0 {
		t.Error("a session left open by a crash is shown")
	}
	h.alone()
	if rows, err := readHistory(dir, now); err != nil || len(rows) != 3 {
		t.Error("closed by Serato:", rows, err)
	}
	// nothing can be written, and nothing is created
	if _, err := win.QuerySQL(h.file, win.SQLReadOnly, `DELETE FROM history_entry`); err == nil {
		t.Error("the database can be changed")
	}
	none := t.TempDir()
	if _, err := readHistory(none, now); err == nil || !strings.HasPrefix(err.Error(), "cannot read the history of Serato: ") {
		t.Error(err)
	}
	if list, _ := os.ReadDir(none); len(list) != 0 {
		t.Error("a database was created")
	}
}

func liveMusic(t *testing.T) string {
	root := t.TempDir()
	for _, s := range [][3]string{{"A", "90", "Am"}, {"B", "91", "Am"}, {"C", "92", "Em"}, {"D", "100", "Am"}, {"A (Remix)", "90", "Am"}, {"C (Clean)", "92.5", "Em"}} {
		fixture.WriteTrack(t, filepath.Join(root, s[0]+".mp3"), s[0], s[1], s[2])
	}
	return root
}

func TestGapFrom(t *testing.T) {
	for _, c := range [][3]float64{{90, 92, 2}, {90, 88, -2}, {75, 151, 0.5}, {150, 74, -2}} {
		if got := gapFrom(c[0], c[1]); got != c[2] {
			t.Errorf("%v: %v", c, got)
		}
	}
}

func TestLive(t *testing.T) {
	root, data := liveMusic(t), t.TempDir()
	in := func(name string) string {
		return disk.Track(disk.Of(root), filepath.Join(root, name))
	}
	h := newHistory(t, data)
	h.run(`INSERT INTO history_session VALUES (1, 1000, -1)`)
	g, srv := startGUI(t, t.TempDir())
	g.library = func() (serato.Library, error) { return serato.Library{Database: data}, nil }
	g.checkClosed = func() error { return errors.New("open") }

	var live struct{ Rows []playRow }
	var next struct{ Rows []trackRow }
	req := request{Source: root, Gap: 3}
	if post(t, srv, "/api/live?token=secret", req, nil) == 200 {
		t.Error("the music was not read")
	}
	post(t, srv, "/api/index?token=secret", req, nil)
	now := time.Now()
	h.play(1, 1, 1, now, in("A.mp3"), "Artist", "A", 90, "Am")
	h.play(2, 1, 2, now, in("B.mp3"), "Artist", "B", 91, "Am")
	if code := post(t, srv, "/api/live?token=secret", req, &live); code != 200 || len(live.Rows) != 2 || live.Rows[0].Title != "B" || live.Rows[0].Path != in("B.mp3") || live.Rows[0].Deck != 2 || live.Rows[0].Key != "8A" {
		t.Fatalf("%d %+v", code, live.Rows)
	}
	titles := func(track string) string {
		t.Helper()
		req.Track = track
		if code := post(t, srv, "/api/live-next?token=secret", req, &next); code != 200 {
			t.Fatal(code)
		}
		var s []string
		for _, r := range next.Rows {
			s = append(s, fmt.Sprint(r.Title, r.Gap))
		}
		return strings.Join(s, " ")
	}
	// without A and its remix, already played, nor D, too fast; C is there once
	if got := titles(in("B.mp3")); got != "C1" {
		t.Error(got)
	}
	// a track from another folder is known by the history alone
	h.play(3, 1, 1, now, "Elsewhere/X.mp3", "", "", 99, "Am")
	if got := titles("Elsewhere/X.mp3"); got != "D1" {
		t.Error(got)
	}
	// when Serato has not written its BPM, it is read in the file
	other := filepath.Join(t.TempDir(), "Y.mp3")
	fixture.WriteTrack(t, other, "Y", "98", "Am")
	y := disk.Track(disk.Of(other), other)
	h.play(4, 1, 2, now, y, "", "", 0, "")
	if got := titles(y); got != "D2" {
		t.Error(got)
	}
	req.Track = in("C.mp3")
	if post(t, srv, "/api/live-next?token=secret", req, nil) == 200 {
		t.Error("a track that was not played is accepted")
	}
	g.checkClosed = func() error { return nil }
	if post(t, srv, "/api/live?token=secret", req, nil) == 200 {
		t.Error("the database is read while Serato is closed")
	}
}

// Set RIDDIMCRATE_LIVE to a number of seconds to see the live tab in a browser,
// with a track started every 15 seconds.
func TestServeLive(t *testing.T) {
	wait, err := time.ParseDuration(os.Getenv("RIDDIMCRATE_LIVE") + "s")
	if err != nil {
		t.Skip("not asked")
	}
	root, data := liveMusic(t), t.TempDir()
	h := newHistory(t, data)
	h.run(`INSERT INTO history_session VALUES (1, 1000, -1)`)
	g, srv := startGUI(t, t.TempDir())
	g.initial.Source, g.settings = root, filepath.Join(t.TempDir(), "settings.json")
	g.library = func() (serato.Library, error) { return serato.Library{Database: data}, nil }
	g.checkClosed = func() error { return errors.New("open") }
	fmt.Println(srv.URL + "/?token=secret")
	path := disk.Track(disk.Of(root), root)
	for i, end := 0, time.Now().Add(wait); time.Now().Before(end); i++ {
		time.Sleep(15 * time.Second)
		h.play(i+1, 1, i%2+1, time.Now(), path+"/"+string("ABCD"[i%4])+".mp3", "", string("ABCD"[i%4]), 0, "")
	}
	srv.CloseClientConnections()
}
