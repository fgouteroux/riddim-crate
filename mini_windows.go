package main

import (
	"errors"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// place is where a window is on the screen.
type place struct {
	X int32 `json:"x"`
	Y int32 `json:"y"`
	W int32 `json:"w"`
	H int32 `json:"h"`
}

// miniPlace returns where to put the small window: where the user left it if
// that is still on the screen, or else at the bottom right.
func miniPlace(want, screen place) place {
	if want.W >= 200 && want.H >= 120 && want.W <= screen.W && want.H <= screen.H &&
		want.X+want.W > screen.X+60 && want.X < screen.X+screen.W-60 && want.Y >= screen.Y-10 && want.Y < screen.Y+screen.H-60 {
		return want
	}
	p := place{W: 380, H: 360}
	p.X, p.Y = screen.X+screen.W-p.W-20, screen.Y+screen.H-p.H-70
	return p
}

// miniWindow makes our window small and keeps it above the others, then puts it
// back as it was.
type miniWindow struct {
	mu     sync.Mutex
	window windows.HWND
	before windowPlacement
}

type windowPlacement struct {
	length, flags, show uint32
	points              [4]int32
	normal              [4]int32
}

func (m *miniWindow) set(on bool, want place) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	const (
		noSize, noMove = 1, 2
		showNormal     = 1
	)
	topMost, notTopMost := ^uintptr(0), ^uintptr(1) // -1 and -2
	setPos := user32.NewProc("SetWindowPos")
	if !on {
		w := m.window
		if w == 0 { // closed while it was small, and opened again at that size
			if w = ownWindow(); w == 0 {
				return nil
			}
			setPos.Call(uintptr(w), notTopMost, 80, 40, 1180, 820, 0)
			return nil
		}
		m.window = 0
		setPos.Call(uintptr(w), notTopMost, 0, 0, 0, 0, noSize|noMove)
		if ok, _, _ := user32.NewProc("SetWindowPlacement").Call(uintptr(w), uintptr(unsafe.Pointer(&m.before))); ok == 0 {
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
	if ok, _, _ := user32.NewProc("GetWindowPlacement").Call(uintptr(w), uintptr(unsafe.Pointer(&m.before))); ok == 0 {
		return errors.New("the size of the window could not be changed")
	}
	user32.NewProc("ShowWindow").Call(uintptr(w), showNormal) // it may be maximized
	metric := func(n uintptr) int32 {
		v, _, _ := user32.NewProc("GetSystemMetrics").Call(n)
		return int32(v)
	}
	p := miniPlace(want, place{metric(76), metric(77), metric(78), metric(79)}) // all the screens
	if ok, _, _ := setPos.Call(uintptr(w), topMost, uintptr(p.X), uintptr(p.Y), uintptr(p.W), uintptr(p.H), 0); ok == 0 {
		return errors.New("the size of the window could not be changed")
	}
	m.window = w
	return nil
}
