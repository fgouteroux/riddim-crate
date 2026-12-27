package main

import (
	"cmp"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"sync"
	"time"
)

//go:embed ui.html
var page []byte

// gui serves the window. It only listens on this computer, and every request
// must carry a random token, so that other web pages cannot use it.
type gui struct {
	host    string
	token   string
	initial options // folder and test output given on the command line

	work     sync.Mutex // one scan or import at a time
	music    *index     // tracks read by the last scan, protected by work
	progress progress
	exported string // last file written for rekordbox, protected by work

	library     func() (library, error) // library of this computer
	checkClosed func() error
	recycle     func(file string) error // nil in test mode
	binRoom     func(volume string) (int64, error)

	mini miniWindow

	log *journal // of what is changed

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
	Without    []string `json:"without"` // versions to leave out
	Kind       string   `json:"kind"`
	Backup     string   `json:"backup"`
	Dest       string   `json:"dest"`
	Title      string   `json:"title"` // of the folder dialog

	Mini  bool  `json:"mini"` // small window above the others
	Place place `json:"place"`

	Settings json.RawMessage `json:"settings,omitempty"`

	// for a set
	Count     int      `json:"count"`
	Direction int      `json:"direction"`
	Juggle    int      `json:"juggle"`
	Dir       string   `json:"dir"`
	Folders   ticks    `json:"folders"`
	Seed      uint64   `json:"seed"`
	Index     int      `json:"index"`
	Skip      []string `json:"skip"`
}

func serveGUI(o options) error {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	g := &gui{host: ln.Addr().String(), token: rand.Text(), initial: o, lastSeen: time.Now(),
		library: localLibrary, checkClosed: checkSeratoClosed, settings: settingsFile(o.out), log: newJournal(o.out)}
	if o.out == "" {
		g.recycle, g.binRoom = recycle, binRoom
	}
	if g.initial.source != "" {
		if abs, err := filepath.Abs(g.initial.source); err == nil {
			g.initial.source = abs
		}
	}
	srv := &http.Server{Handler: g.handler(), ReadHeaderTimeout: 10 * time.Second}
	failed := make(chan error, 1)
	go func() { failed <- srv.Serve(ln) }()

	url := "http://" + g.host + "/?token=" + g.token
	fmt.Println("Opening the window. If it does not appear, open this address:", url)
	if err := openWindow(url); err != nil {
		return fmt.Errorf("cannot open the window: %w", err)
	}

	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case err := <-failed:
			return err
		case <-tick.C:
			if g.abandoned() {
				g.stopCopy()
				g.work.Lock() // let a running import finish
				return srv.Close()
			}
		}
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
			logFile = g.log.file
		}
		return map[string]any{"logFile": logFile, "source": g.initial.source, "name": g.initial.name, "testOutput": g.initial.out,
			"settings": loadSettings(g.settings), "settingsFile": g.settings, "french": json.RawMessage(french)}, nil
	}))
	mux.HandleFunc("POST /api/open-log", api(g.openLog))
	mux.HandleFunc("POST /api/settings", api(g.saveSettings))
	mux.HandleFunc("POST /api/pick", api(func(req request) (any, error) {
		path, err := pickFolder(cmp.Or(req.Title, "Choose your music folder"))
		return map[string]string{"path": path}, err
	}))
	mux.HandleFunc("POST /api/preview", api(g.preview))
	mux.HandleFunc("POST /api/import", api(g.importCrates))
	g.matchRoutes(mux)
	mux.HandleFunc("POST /api/backups", api(g.backups))
	mux.HandleFunc("POST /api/restore", api(g.restore))
	mux.HandleFunc("POST /api/pick-dest", api(func(req request) (any, error) {
		path, err := pickFolder(cmp.Or(req.Title, "Choose the drive or folder that receives the copy"))
		return map[string]string{"path": path}, err
	}))
	mux.HandleFunc("POST /api/copy-plan", api(g.copyPlan))
	mux.HandleFunc("POST /api/copy-start", api(g.copyStart))
	mux.HandleFunc("POST /api/copy-status", api(g.copyStatus))
	mux.HandleFunc("POST /api/copy-stop", api(g.copyStop))
	mux.HandleFunc("POST /api/open-serato", api(func(request) (any, error) {
		return struct{}{}, openSerato()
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
		open, err := seratoRunning()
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

func (g *gui) prepare(req request) (job, error) {
	if req.Source == "" {
		return job{}, errors.New("choose a music folder first")
	}
	return prepare(options{source: req.Source, name: req.Name, update: req.Update, out: g.initial.out, recreate: !req.Follow})
}

func (g *gui) preview(req request) (any, error) {
	g.work.Lock()
	defer g.work.Unlock()
	j, err := g.prepare(req)
	if err != nil {
		return nil, err
	}
	rows := make([]crateRow, len(j.steps))
	for i, s := range j.steps {
		rows[i] = crateRow{Crate: s.crate, Action: s.action.String(), Added: s.added, Total: s.total}
		if s.place != s.crate {
			rows[i].Place = s.place
		}
	}
	return map[string]any{"rows": rows, "target": j.target}, nil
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
	var steps []step
	created, updated := 0, 0
	for _, s := range j.steps {
		if !selected[s.crate] || s.data == nil {
			continue
		}
		steps = append(steps, s)
		if s.action == create {
			created++
		} else {
			updated++
		}
	}
	if len(steps) == 0 {
		return nil, errors.New("nothing to import in this selection")
	}
	j.steps = steps
	backup, err := g.log.run("import folders", j, "music", req.Source)
	if err != nil {
		if backup != "" {
			err = fmt.Errorf("%w (backup: %s)", err, backup)
		}
		return nil, err
	}
	return map[string]any{"created": created, "updated": updated, "backup": backup}, nil
}
