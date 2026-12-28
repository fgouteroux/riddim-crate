package gui

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"riddim-crate/internal/fixture"
	"riddim-crate/internal/job"
)

func startGUI(t *testing.T, out string) (*gui, *httptest.Server) {
	t.Helper()
	g := &gui{token: "secret", initial: job.Options{Out: out}, lastSeen: time.Now()}
	srv := httptest.NewServer(g.handler())
	t.Cleanup(srv.Close)
	g.host = strings.TrimPrefix(srv.URL, "http://")
	return g, srv
}

func post(t *testing.T, srv *httptest.Server, path string, body, answer any) int {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.Post(srv.URL+path, "application/json", strings.NewReader(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if answer != nil {
		if err := json.NewDecoder(res.Body).Decode(answer); err != nil {
			t.Fatal(err)
		}
	}
	return res.StatusCode
}

func TestGUIRefusesOtherPages(t *testing.T) {
	_, srv := startGUI(t, t.TempDir())
	for _, path := range []string{"/", "/?token=wrong", "/events", "/api/import"} {
		if code := post(t, srv, path, request{}, nil); code != http.StatusForbidden {
			t.Errorf("%s: %d, want 403", path, code)
		}
	}
	req, _ := http.NewRequest("GET", srv.URL+"/?token=secret", nil)
	req.Host = "evil.example"
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Errorf("other host: %d, want 403", res.StatusCode)
	}
}

func TestGUIImportsOnlySelection(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	for _, f := range []string{"a.mp3", "One/b.mp3", "Two/c.mp3"} {
		fixture.Touch(t, filepath.Join(root, f))
	}
	_, srv := startGUI(t, out)

	var preview struct{ Rows []crateRow }
	if code := post(t, srv, "/api/preview?token=secret", request{Source: root, Name: "T"}, &preview); code != 200 {
		t.Fatalf("preview: %d", code)
	}
	if len(preview.Rows) != 3 || preview.Rows[0] != (crateRow{Crate: "T", Action: "new", Added: 3, Total: 3}) {
		t.Fatalf("preview: %+v", preview.Rows)
	}
	if files, _ := os.ReadDir(out); len(files) != 0 {
		t.Fatal("the preview wrote files")
	}

	var result struct{ Created, Updated int }
	req := request{Source: root, Name: "T", Crates: []string{"T", "T%%Two", `..\outside`}}
	if code := post(t, srv, "/api/import?token=secret", req, &result); code != 200 || result.Created != 2 {
		t.Fatalf("import: %d, %+v", code, result)
	}
	files, err := os.ReadDir(out)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range files {
		names = append(names, f.Name())
	}
	if got := strings.Join(names, "|"); got != "T%%Two.crate|T.crate" && got != "T.crate|T%%Two.crate" {
		t.Errorf("files: %s", got)
	}

	fixture.Touch(t, filepath.Join(root, "Two", "d.mp3"))
	req.Update = true
	if code := post(t, srv, "/api/import?token=secret", req, &result); code != 200 || result.Updated != 2 {
		t.Errorf("update: %d, %+v", code, result)
	}
}

func TestGUIStopsWhenWindowCloses(t *testing.T) {
	g, srv := startGUI(t, t.TempDir())
	res, err := http.Get(srv.URL + "/events?token=secret")
	if err != nil {
		t.Fatal(err)
	}
	g.mu.Lock()
	g.lastSeen = time.Now().Add(-time.Hour)
	g.mu.Unlock()
	if g.abandoned() {
		t.Error("abandoned while the window is open")
	}
	res.Body.Close()
	for i := 0; ; i++ {
		g.mu.Lock()
		closed := g.clients == 0
		if closed {
			g.lastSeen = time.Now().Add(-time.Minute)
		}
		g.mu.Unlock()
		if closed {
			break
		}
		if i == 100 {
			t.Fatal("the end of the connection was not noticed")
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !g.abandoned() {
		t.Error("still running after the window closed")
	}
}
