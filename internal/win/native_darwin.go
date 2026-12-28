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
	"sync/atomic"
	"unsafe"
)

// macOS only draws windows from the first thread of the program.
func init() { runtime.LockOSThread() }

// CanDrag tells whether a track can be dragged to another program.
func CanDrag() bool { return native.Load() }

var native atomic.Bool // the page is in the window of the program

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

// french tells whether the user reads macOS in French.
func french() bool {
	l := C.rcLanguage()
	defer C.free(unsafe.Pointer(l))
	return strings.HasPrefix(C.GoString(l), "fr")
}
