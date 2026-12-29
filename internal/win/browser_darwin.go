//go:build !cgo

package win

import (
	"fmt"
	"os"
)

func ShowError(msg string) { fmt.Fprintln(os.Stderr, msg) }

// CanDrag is false here: a page of a browser cannot give a file of the disk.
func CanDrag() bool { return false }

// InWindow tells whether the page is in the window of the program.
func InWindow() bool { return false }

// Show opens url in a browser, and returns when serve does.
func Show(url string, _ func(bool) []string, serve func(closed <-chan struct{}) error) error {
	if err := OpenWindow(url); err != nil {
		return fmt.Errorf("cannot open the window: %w", err)
	}
	return serve(nil)
}

// MiniWindow needs the window of the program too.
type MiniWindow struct{}

// Set does nothing when the window is to be put back as it was.
func (m *MiniWindow) Set(on bool, _ Place) error {
	if on {
		return errNotOnMac
	}
	return nil
}

// DragFile needs the window of the program.
func DragFile(string) (bool, error) { return false, errNotOnMac }
