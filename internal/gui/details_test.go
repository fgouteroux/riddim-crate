package gui

import (
	"testing"

	"riddim-crate/internal/fixture"
)

func TestGUICopyDetails(t *testing.T) {
	root, in := fixture.CopiesOf(t)
	_, srv := startGUI(t, t.TempDir())
	var d struct{ Same [][]copyRow }
	if code := post(t, srv, "/api/duplicates?token=secret", request{Source: root}, &d); code != 200 || len(d.Same) != 2 {
		t.Fatalf("%d %+v", code, d)
	}
	best := 0
	for _, g := range d.Same {
		for _, c := range g {
			if c.Best {
				best++
			}
		}
	}
	if best != 2 {
		t.Errorf("%d copies to keep in 2 groups", best)
	}
	var r struct{ Rows []detailRow }
	req := request{Source: root, Tracks: []string{in("A/one.mp3"), in("A/two.mp3")}}
	if code := post(t, srv, "/api/copy-details?token=secret", req, &r); code != 200 || len(r.Rows) != 2 || r.Rows[0].Seconds <= 0 || r.Rows[0].Kbps <= 0 {
		t.Errorf("%d %+v", code, r)
	}
	for _, c := range []struct {
		names []string
		same  bool
	}{{[]string{"A/one.mp3", "B/one.mp3", "C/one.mp3"}, true}, {[]string{"A/long.mp3", "B/long.mp3"}, false}, {[]string{"A/one.mp3", "A/two.mp3"}, false}} {
		var got struct{ Same bool }
		req.Tracks = nil
		for _, n := range c.names {
			req.Tracks = append(req.Tracks, in(n))
		}
		if code := post(t, srv, "/api/compare-copies?token=secret", req, &got); code != 200 || got.Same != c.same {
			t.Errorf("%v: %d %v", c.names, code, got.Same)
		}
	}
	req.Tracks = []string{"Windows/notepad.exe", in("A/one.mp3")}
	if post(t, srv, "/api/compare-copies?token=secret", req, nil) == 200 || post(t, srv, "/api/copy-details?token=secret", req, nil) == 200 {
		t.Error("a file outside the music was read")
	}
}
