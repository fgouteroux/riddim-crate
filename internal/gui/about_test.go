package gui

import (
	"testing"

	"riddim-crate/internal/about"
)

func TestAbout(t *testing.T) {
	g, srv := startGUI(t, t.TempDir())
	opened := ""
	g.browse = func(address string) error { opened = address; return nil }

	var s struct{ About map[string]string }
	if code := post(t, srv, "/api/start?token=secret", request{}, &s); code != 200 || s.About["version"] != about.Version {
		t.Fatalf("%d %+v", code, s)
	}
	for _, kind := range []string{"site", "site-fr", "code"} {
		if code := post(t, srv, "/api/open-page?token=secret", request{Kind: kind}, nil); code != 200 || opened != s.About[kind] || opened == "" {
			t.Errorf("%s: %d, %q opened", kind, code, opened)
		}
	}
	opened = ""
	if code := post(t, srv, "/api/open-page?token=secret", request{Kind: "https://example.com"}, nil); code != 400 || opened != "" {
		t.Errorf("%d, %q opened", code, opened)
	}
}
