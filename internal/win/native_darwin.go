//go:build cgo

package win

// #cgo CFLAGS: -fobjc-arc -mmacosx-version-min=13.0
// #cgo LDFLAGS: -framework AppKit -framework WebKit -mmacosx-version-min=13.0
// #include <stdlib.h>
// #include "native_darwin.h"
import "C"

import (
	"errors"
	"fmt"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"unsafe"
)

// macOS only draws windows from the first thread of the program.
func init() { runtime.LockOSThread() }

// ShowError shows a message until the user closes it. It must be called from the
// main function.
func ShowError(msg string) {
	text := C.CString(msg)
	defer C.free(unsafe.Pointer(text))
	C.rcError(text)
}

// CanDrag tells whether a track can be dragged to another program.
func CanDrag() bool { return native.Load() }

var native atomic.Bool // the page is in the window of the program

// InWindow tells whether the page is in the window of the program, and not in a
// browser.
func InWindow() bool { return native.Load() }

// Show opens url in a window of the program while serve runs, and returns the
// error of serve. The window is closed at the end of serve, and closed is closed
// when the user closes the window: serve must then end by itself. menu gives its texts, in the
// order of native_darwin.h. It must be called from the main function.
func Show(url string, menu func(french bool) []string, serve func(closed <-chan struct{}) error) error {
	list := menu(french())
	texts := make([]*C.char, len(list))
	for i, w := range list {
		texts[i] = C.CString(w)
		defer C.free(unsafe.Pointer(texts[i]))
	}
	address := C.CString(url)
	defer C.free(unsafe.Pointer(address))
	native.Store(true)
	ended, closed := make(chan error, 1), make(chan struct{})
	go func() {
		ended <- serve(closed)
		C.rcClose()
	}()
	if C.rcShow(address, &texts[0]) == 0 { // no screen
		native.Store(false)
		if err := OpenWindow(url); err != nil {
			return fmt.Errorf("cannot open the window: %w", err)
		}
	}
	if native.Load() {
		close(closed)
	}
	return <-ended
}

// DragFile lets the user drop a file of the disk in another program, while the
// button of the mouse is down. It returns when the button is released.
func DragFile(file string) (bool, error) {
	name := C.CString(file)
	defer C.free(unsafe.Pointer(name))
	switch C.rcDrag(name) {
	case 1:
		return true, nil
	case 0, -2: // released before the drag could start
		return false, nil
	case -3:
		return false, errors.New("the file is not there any more")
	case -4:
		return false, errors.New("another track is being dragged")
	}
	return false, errNotOnMac
}

// MiniWindow makes our window small and keeps it above the others, also above a
// program in full screen, then puts it back as it was.
type MiniWindow struct{ mu sync.Mutex }

func (m *MiniWindow) Set(on bool, want Place) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !native.Load() {
		if on {
			return errNotOnMac
		}
		return nil
	}
	var p Place
	number := C.int(0)
	if on {
		number = 1
		s := C.rcScreen(place(want))
		p = miniPlace(want, Place{int32(s.x), int32(s.y), int32(s.w), int32(s.h)})
	}
	if C.rcMini(number, place(p)) == 0 {
		return errors.New("the window of RiddimCrate was not found")
	}
	return nil
}

func place(p Place) C.RCPlace { return C.RCPlace{C.int(p.X), C.int(p.Y), C.int(p.W), C.int(p.H)} }

// french tells whether the user reads macOS in French.
func french() bool {
	l := C.rcLanguage()
	defer C.free(unsafe.Pointer(l))
	return strings.HasPrefix(C.GoString(l), "fr")
}
