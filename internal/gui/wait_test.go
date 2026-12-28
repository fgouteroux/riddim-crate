package gui

import (
	"net/http"
	"testing"
	"time"
)

// The program ends when its own window is closed, but not in the middle of an
// import.
func TestWindowClosed(t *testing.T) {
	g := &gui{clients: 1, seen: true, lastSeen: time.Now()} // the page still answers
	closed, ended := make(chan struct{}), make(chan error, 1)
	g.work.Lock()
	go func() { ended <- g.wait(&http.Server{}, nil, closed) }()
	close(closed)
	select {
	case <-ended:
		t.Fatal("ended during an import")
	case <-time.After(300 * time.Millisecond):
	}
	g.work.Unlock()
	select {
	case err := <-ended:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}
}
