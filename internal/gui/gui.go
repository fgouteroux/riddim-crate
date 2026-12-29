// Package gui is the window: a page, ui.html, and the small web server behind
// it, which only this computer can reach.
package gui

import (
	"cmp"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"sync"
	"time"

	"riddim-crate/internal/about"
	"riddim-crate/internal/job"
	"riddim-crate/internal/music"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

//go:embed ui.html
var page []byte

// gui serves the window. It only listens on this computer, and every request
// must carry a random token, so that other web pages cannot use it.
type gui struct {
	host    string
	token   string
	initial job.Options // folder and test output given on the command line

	work     sync.Mutex   // one scan or import at a time
	music    *music.Index // tracks read by the last scan, protected by work
	progress music.Progress
	exported string // last file written for rekordbox, protected by work

	library     func() (serato.Library, error)      // library of this computer
	target      func(volume string) (string, error) // folder of the crates, for the demo
	checkClosed func() error
	recycle     func(file string) error // nil in test mode
	binRoom     func(volume string) (int64, error)

	browse func(address string) error // opens the usual browser

	mini win.MiniWindow

	log *job.Journal // of what is changed

	home string // folder of the user, for the skill; "" in test mode

	settings     string // file of the preferences
	settingsLock sync.Mutex

	mu       sync.Mutex
	clients  int
	lastSeen time.Time
	seen     bool

	copy       copyState // protected by mu
	cancelCopy func()
}

type crateRow struct {
	Crate  string `json:"crate"`
	Action string `json:"action"`
	Added  int    `json:"added"`
	Total  int    `json:"total"`
	Place  string `json:"place"` // only if the crate was moved in Serato
}

type request struct {
	Source string   `json:"source"`
	Name   string   `json:"name"`
	Update bool     `json:"update"`
	Crate  string   `json:"crate"`  // automatic crate to list
	Follow bool     `json:"follow"` // recognize the crates moved in Serato
	Crates []string `json:"crates"`

	Query      string   `json:"query"`
	Track      string   `json:"track"`
	Tracks     []string `json:"tracks"`
	Gap        float64  `json:"gap"`
	SameRiddim bool     `json:"sameRiddim"`
	GoodKey    bool     `json:"goodKey"`
	Words      string   `json:"words"`   // see goodWords
	Quality    int      `json:"quality"` // smallest bitrate, in kbit/s
	Without    []string `json:"without"` // versions to leave out
	Kind       string   `json:"kind"`
	Backup     string   `json:"backup"`
	Dest       string   `json:"dest"`
	Title      string   `json:"title"` // of the folder dialog

	Mini  bool      `json:"mini"` // small window above the others
	Place win.Place `json:"place"`

	// for the log
	Days int    `json:"days"`
	Op   string `json:"op"`

	Settings json.RawMessage `json:"settings,omitempty"`

	Evening int64 `json:"evening"` // session of Serato

	// for a set
	Count     int         `json:"count"`
	Direction int         `json:"direction"`
	Juggle    int         `json:"juggle"`
	Dir       string      `json:"dir"`
	Folders   music.Ticks `json:"folders"`
	Seed      uint64      `json:"seed"`
	Index     int         `json:"index"`
	Skip      []string    `json:"skip"`
	Wanted    []string    `json:"wanted"` // tracks that must be in the set, besides the first one
}

func Serve(o job.Options) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	g := &gui{host: ln.Addr().String(), token: rand.Text(), initial: o, lastSeen: time.Now(),
		checkClosed: serato.CheckSeratoClosed, settings: job.SettingsFile(o.Out), log: job.NewJournal(o.Out), browse: win.OpenPage}
	g.library = func() (serato.Library, error) {
		l, err := serato.LocalLibrary()
		return job.WithBackups(l, g.settings), err
	}
	if o.Out == "" {
		g.recycle, g.binRoom = win.Recycle, win.BinRoom
		g.home, _ = os.UserHomeDir()
	}
	if g.initial.Source != "" {
		if abs, err := filepath.Abs(g.initial.Source); err == nil {
			g.initial.Source = abs
		}
	}
	srv := &http.Server{Handler: g.handler(), ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()

	if o.Out == "" {
		defer keepCrash(g.settings)()
	}
	url := "http://" + g.host + "/?token=" + g.token
	fmt.Println("Opening the window. If it does not appear, open this address:", url)
	return win.Show(url, g.menu, func(closed <-chan struct{}) error { return g.wait(srv, failed, closed) })
}

// crashName is next to the preferences.
const crashName = "riddimcrate-crash.txt"

// keepCrash writes why the program stops by itself in a file: started with a
// double-click, it has nowhere else to say it. The file is removed at a normal
// end if it is empty.
func keepCrash(settings string) (end func()) {
	if settings == "" {
		return func() {}
	}
	name := filepath.Join(filepath.Dir(settings), crashName)
	mode := os.O_APPEND
	if info, err := os.Stat(name); err == nil && info.Size() > 1<<20 {
		mode = os.O_TRUNC
	}
	if os.MkdirAll(filepath.Dir(name), 0o755) != nil {
		return func() {}
	}
	f, err := os.OpenFile(name, mode|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return func() {}
	}
	defer f.Close() // Go keeps its own copy
	if debug.SetCrashOutput(f, debug.CrashOptions{}) != nil {
		return func() {}
	}
	return func() {
		debug.SetCrashOutput(nil, debug.CrashOptions{})
		if info, err := os.Stat(name); err == nil && info.Size() == 0 {
			os.Remove(name)
		}
	}
}

// wait returns when the window is closed, or if the server fails. closed tells it
// for the window of the program. For a browser, the end of its connection does.
func (g *gui) wait(srv *http.Server, failed <-chan error, closed <-chan struct{}) error {
	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-failed:
			return err
		case <-closed:
		case <-tick.C:
			if win.InWindow() || !g.abandoned() {
				continue
			}
		}
		g.stopCopy()
		g.work.Lock() // let a running import finish
		return srv.Close()
	}
}

// abandoned reports whether the window was closed, or never opened.
func (g *gui) abandoned() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	limit := 1500 * time.Millisecond // reloading the page takes less than that
	if !g.seen {
		limit = 2 * time.Minute
	}
	return g.clients == 0 && time.Since(g.lastSeen) > limit
}

func (g *gui) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(page)
	})
	mux.HandleFunc("GET /events", g.events)
	mux.HandleFunc("GET /audio", g.listen)
	mux.HandleFunc("POST /api/start", api(func(request) (any, error) {
		logFile := ""
		if g.log != nil {
			logFile = g.log.File
		}
		return map[string]any{"logFile": logFile, "source": g.initial.Source, "name": g.initial.Name, "testOutput": g.initial.Out,
			"settings": loadSettings(g.settings), "settingsFile": g.settings, "french": json.RawMessage(french), "mac": ownWords(), "drag": win.CanDrag(),
			"about": map[string]string{"version": about.Version, "site": about.Site, "site-fr": about.SiteFR, "code": about.Code, "goLicense": about.GoLicense}}, nil
	}))
	mux.HandleFunc("POST /api/log", api(g.readLog))
	mux.HandleFunc("POST /api/open-log", api(g.openLog))
	mux.HandleFunc("POST /api/open-page", api(g.openPage))
	mux.HandleFunc("POST /api/settings", api(g.saveSettings))
	mux.HandleFunc("POST /api/skills", api(g.skillStates))
	mux.HandleFunc("POST /api/install-skill", api(g.installSkill))
	mux.HandleFunc("POST /api/pick", api(func(req request) (any, error) {
		path, err := win.PickFolder(cmp.Or(req.Title, "Choose your music folder"))
		return map[string]string{"path": path}, err
	}))
	mux.HandleFunc("POST /api/preview", api(g.preview))
	mux.HandleFunc("POST /api/import", api(g.importCrates))
	g.matchRoutes(mux)
	mux.HandleFunc("POST /api/backups", api(g.backups))
	mux.HandleFunc("POST /api/pick-backups", api(func(req request) (any, error) {
		path, err := win.PickFolder(cmp.Or(req.Title, "Choose the folder that receives the backups"))
		if err != nil || path == "" {
			return map[string]string{"path": ""}, err
		}
		l, err := g.library()
		if err == nil {
			err = job.CheckBackupFolder(l, path)
		}
		return map[string]string{"path": path}, err
	}))
	mux.HandleFunc("POST /api/reveal-backups", api(g.revealBackups))
	mux.HandleFunc("POST /api/remove-backup", api(g.removeBackup))
	mux.HandleFunc("POST /api/backup-now", api(g.backupNow))
	mux.HandleFunc("POST /api/backup-crates", api(g.backupCrates))
	mux.HandleFunc("POST /api/backup-tracks", api(g.backupTracks))
	mux.HandleFunc("POST /api/restore", api(g.restore))
	mux.HandleFunc("POST /api/pick-dest", api(func(req request) (any, error) {
		path, err := win.PickFolder(cmp.Or(req.Title, "Choose the drive or folder that receives the copy"))
		return map[string]string{"path": path}, err
	}))
	mux.HandleFunc("POST /api/copy-plan", api(g.copyPlan))
	mux.HandleFunc("POST /api/copy-start", api(g.copyStart))
	mux.HandleFunc("POST /api/copy-status", api(g.copyStatus))
	mux.HandleFunc("POST /api/copy-stop", api(g.copyStop))
	mux.HandleFunc("POST /api/open-serato", api(func(request) (any, error) {
		return struct{}{}, serato.OpenSerato()
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != g.host || r.URL.Query().Get("token") != g.token {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy",
			"default-src 'none'; connect-src 'self'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; img-src data:; media-src 'self'; frame-ancestors 'none'")
		mux.ServeHTTP(w, r)
	})
}

// api wraps a function that takes and returns JSON.
func api(fn func(request) (any, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		var req request
		err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req)
		var res any
		if err == nil {
			res, err = fn(req)
		}
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			res = map[string]string{"error": err.Error()}
		}
		json.NewEncoder(w).Encode(res)
	}
}

// events keeps a connection open with the window: it sends the state of
// Serato, and its end tells that the window was closed.
func (g *gui) events(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.clients++
	g.seen = true
	g.mu.Unlock()
	defer func() {
		g.mu.Lock()
		g.clients--
		g.lastSeen = time.Now()
		g.mu.Unlock()
	}()

	w.Header().Set("Content-Type", "text/event-stream")
	rc := http.NewResponseController(w)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		open, err := serato.SeratoRunning()
		if _, werr := fmt.Fprintf(w, "data: {\"open\":%t,\"known\":%t}\n\n", open, err == nil); werr != nil {
			return
		}
		if rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func (g *gui) prepare(req request) (job.Job, error) {
	if req.Source == "" {
		return job.Job{}, errors.New("choose a music folder first")
	}
	return job.Prepare(job.Options{Source: req.Source, Name: req.Name, Update: req.Update, Out: g.initial.Out, Recreate: !req.Follow})
}

func (g *gui) preview(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	j, err := g.prepare(req)
	if err != nil {
		return nil, err
	}
	rows := make([]crateRow, len(j.Steps))
	for i, s := range j.Steps {
		rows[i] = crateRow{Crate: s.Crate, Action: s.Action.String(), Added: s.Added, Total: s.Total}
		if s.Place != s.Crate {
			rows[i].Place = s.Place
		}
	}
	return map[string]any{"rows": rows, "target": j.Target}, nil
}

// importCrates scans the music again and writes only the selected crates.
func (g *gui) importCrates(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	j, err := g.prepare(req)
	if err != nil {
		return nil, err
	}
	selected := make(map[string]bool, len(req.Crates))
	for _, c := range req.Crates {
		selected[c] = true
	}
	var steps []serato.Step
	created, updated := 0, 0
	for _, s := range j.Steps {
		if !selected[s.Crate] || s.Data == nil {
			continue
		}
		steps = append(steps, s)
		if s.Action == serato.Create {
			created++
		} else {
			updated++
		}
	}
	if len(steps) == 0 {
		return nil, errors.New("nothing to import in this selection")
	}
	j.Steps = steps
	backup, err := g.log.Run("import folders", j, "music", req.Source)
	if err != nil {
		if backup != "" {
			err = fmt.Errorf("%w (backup: %s)", err, backup)
		}
		return nil, err
	}
	return map[string]any{"created": created, "updated": updated, "backup": backup}, nil
}
