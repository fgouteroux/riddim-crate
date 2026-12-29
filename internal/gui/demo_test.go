package gui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/fixture"
	"riddim-crate/internal/job"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

// The artists and the songs of the demo do not exist.
const demoSongs = `Reggae/Roots|Marlon Tide|Morning Over Kingston|74|Am
Reggae/Roots|Sister Ayanna|Stand Up Strong|75|Am
Reggae/Roots|The Zion Lights|River of Peace|76|Em
Reggae/Roots|Papa Lennox|Old Time Sound|73|Dm
Reggae/Roots|Sister Ayanna|Children of the Sun|77|Em
Reggae/Lovers rock|Delroy Hart|Hold Me Tonight|78|C
Reggae/Lovers rock|Carla Bloom|Second Chance|79|G
Reggae/Lovers rock|Delroy Hart|Letter From You|76|Am
Reggae/Lovers rock|Carla Bloom|Sweet Like Mango|80|Em
Dancehall/Harbour Light Riddim|Kingfisher|Run the Harbour|94|Am
Dancehall/Harbour Light Riddim|Lady Saffron|Dance Till Morning|94|Am
Dancehall/Harbour Light Riddim|Bigga Stone|Money Pull Up (Raw)|94|Am
Dancehall/Harbour Light Riddim|Tanya Blaze|One More Night|94|Am
Dancehall/Harbour Light Riddim|Kingfisher & Lady Saffron|Captain|94|Am
Dancehall/Pepper Pot Riddim|Bigga Stone|Hot Like Pepper (Clean)|96|Em
Dancehall/Pepper Pot Riddim|Tanya Blaze|Wine Slow|96|Em
Dancehall/Pepper Pot Riddim|Jah Percy|Street Corner|96|Em
Dancehall/Pepper Pot Riddim|Lady Saffron|Queen of the Yard|96|Em
Dancehall/2026|Kingfisher|Gold Chain|95|Am
Dancehall/2026|Mista Volt|Bounce Pon It (Intro)|95|Em
Dancehall/2026|Tanya Blaze|Weekend Love (Remix)|93|Dm
Dancehall/2026|Jah Percy|No Bad Vibes|92|C
Dancehall/2026|Mista Volt|Lights Out|97|Bm
Hip-Hop|North Avenue|Paper Planes at Midnight|93|Am
Hip-Hop|DJ Orbit|Block Party (Clean)|95|Em
Hip-Hop|Lena Cross|Queens Never Sleep|91|Dm
Hip-Hop|North Avenue|City on Fire (Dirty)|96|Am
Soul|The Velvet Five|Never Too Late|96|C
Soul|Ruth Ellison|Shine a Light|94|Em
Soul|The Velvet Five|Sunday Kind of Feeling|92|G
Pop|Nova Lane|Neon Hearts|104|Am
Pop|Nova Lane|Neon Hearts (Extended)|104|Am
Pop|Eli Ward|Summer Without You|102|C
Pop|Mira Sol|Golden Hour Drive|100|Em
Pop|Mira Sol|Echo (Acoustic Cover)|98|G`

// Set RIDDIMCRATE_DEMO to an empty folder to see the whole window on false
// music, for the pictures of the documentation. It stops when a file named stop
// appears there.
func TestServeDemo(t *testing.T) {
	root := os.Getenv("RIDDIMCRATE_DEMO")
	if root == "" {
		t.Skip("not asked")
	}
	music := filepath.Join(root, "Music")
	song := func(artist, title, bpm, key string, frames int, seed byte) string {
		sound := fixture.MP3(frames)
		for at := 100; at < len(sound); at += 417 {
			sound[at], sound[at+50] = seed, byte(at/417)
		}
		sound[46], sound[47] = byte(frames>>8), byte(frames)
		if q := [][2]int{{128, 417}, {320, 1044}, {192, 626}, {320, 1044}}[seed%4]; q[0] != 128 {
			var wide []byte
			for at := 0; at < len(sound); at += 417 {
				frame := make([]byte, q[1])
				copy(frame, sound[at:at+417])
				frame[2] = map[int]byte{192: 0xb0, 320: 0xe0}[q[0]]
				wide = append(wide, frame...)
			}
			binary.BigEndian.PutUint32(wide[48:], uint32(len(wide)))
			sound = wide
		}
		f := [][]byte{fixture.Frame(3, "TIT2", fixture.Text(title)), fixture.Frame(3, "TPE1", fixture.Text(artist))}
		if bpm != "" {
			f = append(f, fixture.Frame(3, "TBPM", fixture.Text(bpm)), fixture.Frame(3, "TKEY", fixture.Text(key)))
		}
		if seed%3 == 0 {
			f = append(f, fixture.Markers(0, 40, 90))
		}
		return string(append(fixture.ID3(3, f...), sound...))
	}
	name := func(artist, title string) string { return artist + " - " + title + ".mp3" }
	for i, l := range strings.Split(demoSongs, "\n") {
		s := strings.Split(l, "|")
		data := song(s[1], s[2], s[3], s[4], 6000+i*97, byte(i+1))
		fixture.Put(t, filepath.Join(music, s[0], name(s[1], s[2])), data)
		if i%5 == 0 && i < 30 {
			fixture.Put(t, filepath.Join(music, "Downloads", name(s[1], s[2])), data)
		}
		if i == 6 {
			fixture.Put(t, filepath.Join(music, "Downloads", "Not finished.mp3"), data[:len(data)/3])
			fixture.Put(t, filepath.Join(music, "Downloads", "Error page.mp3"), "<!DOCTYPE html><html><body>Not found</body></html>")
			fixture.Put(t, filepath.Join(music, "Downloads", "SWEETL~1.mp3"), song("", "", "", "", 6100, 200))
		}
	}
	wrap := func(s string) string {
		return "RIFF\x00\x00\x00\x00WAVEfmt \x04\x00\x00\x00\x55\x00\x02\x00data" + string(binary.LittleEndian.AppendUint32(nil, uint32(len(s)))) + s
	}
	fixture.Put(t, filepath.Join(music, "Dancehall", "Pepper Pot Riddim", "Cutlass Dan - Run It Back.mp3"), wrap(string(fixture.MP3(7000))))
	fixture.Put(t, filepath.Join(music, "Soul", "Ruby Lane - Leave the Porch Light On.mp3"), wrap(string(fixture.MP3(8200))))
	fixture.Put(t, filepath.Join(music, "Reggae", "Roots", name("Papa Lennox", "Old Time Sound (Live)")), song("Papa Lennox", "Old Time Sound", "73", "Dm", 7300, 99))

	data := filepath.Join(root, "Library")
	if err := os.MkdirAll(data, 0o755); err != nil {
		t.Fatal(err)
	}
	h := newHistory(t, data)
	h.run(`INSERT INTO history_session VALUES (1, 1000, -1), (2, 1000, 2000), (3, 1000, 2000), (4, 1000, 2000), (5, 1000, 2000)`)
	for i := range 60 { // three former evenings
		s := strings.Split(strings.Split(demoSongs, "\n")[i*i%23], "|")
		file := disk.Track(disk.Of(music), filepath.Join(music, s[0], name(s[1], s[2])))
		h.play(100+i, 2+i%3, i%2+1, time.Now().Add(time.Duration(i*3-60*24*(1+i%3*20))*time.Minute), file, s[1], s[2], 0, "")
	}
	h.run(`UPDATE history_entry SET end_time = start_time + 180`)
	// The last Saturday, for the picture of the past events: the seconds on the
	// deck of each song. One was only tried, one was cut short, one was left stopped.
	saturday := time.Now()
	saturday = saturday.AddDate(0, 0, -1-int(saturday.Weekday()))
	at := time.Date(saturday.Year(), saturday.Month(), saturday.Day(), 22, 4, 0, 0, time.Local)
	for i, p := range [][2]int{{0, 152}, {2, 171}, {1, 148}, {5, 187}, {6, 21}, {8, 176}, {23, 214}, {21, 48}, {9, 203}, {10, 179}, {13, 662}, {19, 196}, {15, 188}, {16, 171}, {30, 243}, {32, 226}} {
		s := strings.Split(strings.Split(demoSongs, "\n")[p[0]], "|")
		file := disk.Track(disk.Of(music), filepath.Join(music, s[0], name(s[1], s[2])))
		h.play(200+i, 5, i%2+1, at, file, s[1], s[2], 0, "")
		h.run(fmt.Sprintf(`UPDATE history_entry SET end_time = start_time + %d WHERE id = %d`, p[1], 200+i))
		at = at.Add(time.Duration(min(p[1], 230)-12) * time.Second)
	}
	for i, s := range [][5]string{{"Reggae/Roots", "Sister Ayanna", "Stand Up Strong"}, {"Reggae/Lovers rock", "Carla Bloom", "Second Chance"},
		{"Dancehall/2026", "Jah Percy", "No Bad Vibes"}, {"Dancehall/Harbour Light Riddim", "Kingfisher", "Run the Harbour"}} {
		file := disk.Track(disk.Of(music), filepath.Join(music, s[0], name(s[1], s[2])))
		h.play(i+1, 1, i%2+1, time.Now().Add(time.Duration(i*3-10)*time.Minute), file, s[1], s[2], 0, "")
	}

	l := serato.Library{Serato: filepath.Join(root, "Serato", "_Serato_"), Database: data, Backups: filepath.Join(root, "Serato"), Music: filepath.Join(root, "Serato")}
	crate := func(as string, songs ...int) {
		var paths []string
		for _, i := range songs {
			s := strings.Split(strings.Split(demoSongs, "\n")[i], "|")
			paths = append(paths, disk.Track(disk.Of(music), filepath.Join(music, s[0], name(s[1], s[2]))))
		}
		fixture.Put(t, filepath.Join(l.Serato, "Subcrates", as+".crate"), string(serato.AppendTracks(serato.NewCrate(), paths)))
	}
	crate("Music%%Reggae%%Roots", 0, 1, 2, 3, 4)
	crate("Music%%Reggae%%Lovers rock", 5, 6, 7, 8)
	crate("Music%%Dancehall%%2026", 18, 19, 20)
	crate("Music%%Soul", 27, 28, 29)
	crate("Saturday night", 1, 9, 13, 18)
	dir, err := l.Backup()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, filepath.Join(l.Backups, "serato-backup-"+time.Now().AddDate(0, 0, -2).Format("2006-01-02")+"-184210")); err != nil {
		t.Fatal(err)
	}
	crate("Music%%Reggae%%Roots", 0, 1, 2, 4)
	crate("Music%%Dancehall%%2026", 18, 19, 20, 21, 22)
	crate("Auto - Most played", 6, 9, 1)
	crate("Auto - Sets%%Harbour evening", 9, 10, 11, 12, 13, 18, 19, 23, 28)
	if err := os.Remove(filepath.Join(l.Serato, "Subcrates", "Saturday night.crate")); err != nil {
		t.Fatal(err)
	}

	g, srv := startGUI(t, "")
	g.initial.Source, g.settings = music, filepath.Join(root, "settings.json")
	g.library = func() (serato.Library, error) { return job.WithBackups(l, g.settings), nil }
	g.home = filepath.Join(root, "Home")
	g.recycle = os.Remove
	g.target = func(string) (string, error) { return filepath.Join(l.Serato, "Subcrates"), nil }
	g.log, g.browse = &job.Journal{File: filepath.Join(root, job.JournalName)}, win.OpenPage
	g.checkClosed = func() error { return errors.New("open") }
	g.binRoom = func(string) (int64, error) { return 1 << 34, nil }
	fmt.Println(srv.URL + "/?token=secret")
	for {
		time.Sleep(time.Second)
		if _, err := os.Stat(filepath.Join(root, "stop")); err == nil {
			srv.CloseClientConnections()
			return
		}
	}
}
