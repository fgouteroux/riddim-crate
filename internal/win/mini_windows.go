package win

import (
	"errors"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// MiniWindow makes our window small and keeps it above the others, then puts it
// back as it was.
type MiniWindow struct {
	mu     sync.Mutex
	window windows.HWND
	before windowPlacement
}

type windowPlacement struct {
	length, flags, show uint32
	points              [4]int32
	normal              [4]int32
}

func (m *MiniWindow) Set(on bool, want Place) (err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	usualSizes(func() { err = m.set(on, want) })
	return err
}

func (m *MiniWindow) set(on bool, want Place) error {
	const (
		noSize, noMove = 1, 2
		showNormal     = 1
	)
	topMost, notTopMost := ^uintptr(0), ^uintptr(1) // -1 and -2
	setPos := User32.NewProc("SetWindowPos")
	if !on {
		w := m.window
		if w == 0 && native.Load() != 0 { // it always opens large
			return nil
		}
		if w == 0 { // closed while it was small, and opened again at that size
			if w = ownWindow(); w == 0 {
				return nil
			}
			setPos.Call(uintptr(w), notTopMost, 80, 40, 1180, 820, 0)
			return nil
		}
		m.window = 0
		small.Store(false)
		setPos.Call(uintptr(w), notTopMost, 0, 0, 0, 0, noSize|noMove)
		if ok, _, _ := User32.NewProc("SetWindowPlacement").Call(uintptr(w), uintptr(unsafe.Pointer(&m.before))); ok == 0 {
			return errors.New("the size of the window could not be changed")
		}
		return nil
	}
	if m.window != 0 {
		return nil
	}
	w := ownWindow()
	if w == 0 {
		return errors.New("the window of RiddimCrate was not found")
	}
	m.before = windowPlacement{length: uint32(unsafe.Sizeof(windowPlacement{}))}
	if ok, _, _ := User32.NewProc("GetWindowPlacement").Call(uintptr(w), uintptr(unsafe.Pointer(&m.before))); ok == 0 {
		return errors.New("the size of the window could not be changed")
	}
	User32.NewProc("ShowWindow").Call(uintptr(w), showNormal) // it may be maximized
	metric := func(n uintptr) int32 {
		v, _, _ := User32.NewProc("GetSystemMetrics").Call(n)
		return int32(v)
	}
	small.Store(true)
	p := miniPlace(want, Place{metric(76), metric(77), metric(78), metric(79)}) // all the screens
	if ok, _, _ := setPos.Call(uintptr(w), topMost, uintptr(p.X), uintptr(p.Y), uintptr(p.W), uintptr(p.H), 0); ok == 0 {
		small.Store(false)
		return errors.New("the size of the window could not be changed")
	}
	m.window = w
	if native.Load() != 0 {
		post(w, msgTellPlace)
	}
	return nil
}
