package gui

import (
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestGUIListen(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "Été & co #1.mp3")
	fixture.Put(t, file, "0123456789")
	fixture.Put(t, filepath.Join(root, "secret.txt"), "secret")
	_, srv := startGUI(t, t.TempDir())
	get := func(file, bytes, token string) (int, string, string) {
		track := filepath.ToSlash(strings.TrimPrefix(file, filepath.VolumeName(file)+`\`))
		req, _ := http.NewRequest("GET", srv.URL+"/audio?token="+token+"&track="+url.QueryEscape(track), nil)
		if bytes != "" {
			req.Header.Set("Range", "bytes="+bytes)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b), res.Header.Get("Content-Type")
	}
	if code, _, _ := get(file, "", "secret"); code != 404 {
		t.Errorf("before the music is read: %d", code)
	}
	post(t, srv, "/api/index?token=secret", request{Source: root}, nil)
	if code, body, kind := get(file, "3-5", "secret"); code != 206 || body != "345" || kind != "audio/mpeg" {
		t.Errorf("part of a track: %d %q %s", code, body, kind)
	}
	if code, _, _ := get(filepath.Join(root, "secret.txt"), "", "secret"); code != 404 {
		t.Errorf("other file: %d", code)
	}
	if code, _, _ := get(file, "", "wrong"); code != 403 {
		t.Errorf("wrong token: %d", code)
	}
}
