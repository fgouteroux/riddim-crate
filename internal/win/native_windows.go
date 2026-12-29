package win

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The background of the page, --bg in ui.html.
const darkR, darkG, darkB = 0x14, 0x15, 0x17

// native is the window of the program, or 0 if the page is in a browser.
var native atomic.Uintptr

// InWindow tells whether the page is in the window of the program, and not in a
// browser.
func InWindow() bool { return native.Load() != 0 }

// small tells whether MiniWindow made it small.
var small atomic.Bool

const (
	msgDestroy    = 0x0002
	msgMove       = 0x0003
	msgSize       = 0x0005
	msgSetFocus   = 0x0007
	msgClose      = 0x0010
	msgMinMax     = 0x0024
	msgTimer      = 0x0113
	msgDPIChanged = 0x02E0
	msgEnd        = 0x8000 // ours: close, from another thread
	msgTellPlace  = 0x8001 // ours: tell the page where the small window is
	msgLost       = 0x8002 // ours: WebView2 stopped
)

// nativeWindow is what the thread of the window knows. There is only one.
type nativeWindow struct {
	handle windows.HWND
	create *windows.Proc
	url    string
	began  time.Time // last start of WebView2
	web    *webView
	err    error // why the page could not be shown
}

var duringMessage func() // for the tests

var (
	shown         *nativeWindow // only used by the thread of the window
	registerClass = sync.OnceValues(newClass)
)

func newClass() (*uint16, error) {
	name, err := windows.UTF16PtrFromString("RiddimCrate")
	if err != nil {
		return nil, err
	}
	var module windows.Handle
	if err := windows.GetModuleHandleEx(0, nil, &module); err != nil {
		return nil, err
	}
	const (
		image, shared = 1, 0x8000 // LoadImage
		program       = 1         // number of the icon, in tools/resources
		arrow         = 32512
	)
	size := func(metric uintptr) uintptr { v, _, _ := User32.NewProc("GetSystemMetrics").Call(metric); return v }
	load := User32.NewProc("LoadImageW")
	icon, _, _ := load.Call(uintptr(module), program, image, size(11), size(12), shared)
	iconSmall, _, _ := load.Call(uintptr(module), program, image, size(49), size(50), shared)
	cursor, _, _ := User32.NewProc("LoadCursorW").Call(0, arrow)
	brush, _, _ := windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateSolidBrush").Call(darkR | darkG<<8 | darkB<<16)
	class := struct {
		size, style         uint32
		proc                uintptr
		classExtra, extra   int32
		instance            windows.Handle
		icon, cursor, brush uintptr
		menu, name          *uint16
		iconSmall           uintptr
	}{proc: windows.NewCallback(windowMessage), instance: module, icon: icon, cursor: cursor, brush: brush, name: name, iconSmall: iconSmall}
	class.size = uint32(unsafe.Sizeof(class))
	if ok, _, err := User32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); ok == 0 {
		return nil, err
	}
	return name, nil
}

// scaled is a size on the screen of the window, from one at 100 %.
func scaled(window windows.HWND, size int32) int32 {
	dpi, _, _ := User32.NewProc("GetDpiForWindow").Call(uintptr(window))
	if dpi == 0 {
		return size
	}
	return size * int32(dpi) / 96
}

func windowMessage(window windows.HWND, msg uint32, w, l uintptr) uintptr {
	if duringMessage != nil {
		duringMessage()
	}
	usual := func() uintptr {
		r, _, _ := User32.NewProc("DefWindowProcW").Call(uintptr(window), uintptr(msg), w, l)
		return r
	}
	s := shown
	if s == nil || s.handle != window {
		return usual()
	}
	switch msg {
	case msgMove:
		if s.web != nil {
			s.web.moved()
			s.tellPlace()
		}
	case msgSize:
		const minimized = 1
		if s.web != nil && w != minimized {
			s.web.fit(window)
			s.tellPlace()
		}
	case msgSetFocus:
		if s.web != nil {
			s.web.focus()
		}
	case msgMinMax:
		width, height := int32(360), int32(300)
		if small.Load() {
			width, height = 200, 120
		}
		sizes := *(**[5][2]int32)(unsafe.Pointer(&l)) // MINMAXINFO
		sizes[3] = [2]int32{scaled(window, width), scaled(window, height)}
		return 0
	case msgDPIChanged: // moved to a screen with another scale
		r := *(**windows.Rect)(unsafe.Pointer(&l))
		const noZOrder, noActivate = 4, 16
		User32.NewProc("SetWindowPos").Call(uintptr(window), 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), noZOrder|noActivate)
		return 0
	case msgTimer:
		User32.NewProc("KillTimer").Call(uintptr(window), w)
		if s.web == nil {
			s.fail(errNoAnswer)
		}
		return 0
	case msgTellPlace:
		s.tellPlace()
		return 0
	case msgLost:
		if s.web != nil {
			s.web.close()
			s.web = nil
		}
		if time.Since(s.began) < 10*time.Second { // it cannot run here
			destroy(window)
		} else {
			s.start()
		}
		return 0
	case msgClose, msgEnd:
		destroy(window)
		return 0
	case msgDestroy:
		if s.web != nil {
			s.web.close()
			s.web = nil
		}
		User32.NewProc("PostQuitMessage").Call(0)
		return 0
	}
	return usual()
}

func (s *nativeWindow) fail(err error) {
	s.err = err
	destroy(s.handle)
}

// tellPlace gives the page the place of the small window, that it keeps for the
// next time: WebView2 only tells it about its own part of the window.
func (s *nativeWindow) tellPlace() {
	if s.web == nil || !small.Load() {
		return
	}
	var r windows.Rect
	usualSizes(func() {
		User32.NewProc("GetWindowRect").Call(uintptr(s.handle), uintptr(unsafe.Pointer(&r)))
	})
	if place, err := json.Marshal(Place{r.Left, r.Top, r.Right - r.Left, r.Bottom - r.Top}); err == nil {
		s.web.run("window.miniPlace = " + string(place))
	}
}

// usualSizes runs fn with the sizes of a screen at 100 %, whatever its scale:
// the place of the small window is kept that way. The thread must be locked.
func usualSizes(fn func()) {
	set := User32.NewProc("SetThreadDpiAwarenessContext") // since Windows 10, 1607
	if set.Find() != nil {
		fn()
		return
	}
	const unaware = ^uintptr(0) // -1
	before, _, _ := set.Call(unaware)
	defer set.Call(before)
	fn()
}

// openNative makes the window, still empty, on this thread.
func openNative(url string) (*nativeWindow, error) {
	create, err := webViewCreator()
	if err != nil {
		return nil, err
	}
	// before the first window, so that Windows does not enlarge a blurred picture
	// of it; it fails if this was already chosen
	if aware := User32.NewProc("SetProcessDpiAwarenessContext"); aware.Find() == nil {
		const perMonitor = ^uintptr(3) // -4
		aware.Call(perMonitor)
	}
	class, err := registerClass()
	if err != nil {
		return nil, err
	}
	const overlapped, clipChildren, useDefault = 0xCF0000, 0x2000000, 0x80000000
	handle, _, err := User32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(class)), // its title too
		overlapped|clipChildren, useDefault, useDefault, 1180, 820, 0, 0, 0, 0)
	if handle == 0 {
		return nil, err
	}
	s := &nativeWindow{handle: windows.HWND(handle), create: create, url: url}
	shown = s
	dark := int32(1)
	const darkTitle = 20 // refused by the first versions of Windows 10
	windows.DwmSetWindowAttribute(s.handle, darkTitle, unsafe.Pointer(&dark), uint32(unsafe.Sizeof(dark)))
	s.place()
	User32.NewProc("ShowWindow").Call(handle, windows.SW_SHOWNORMAL)
	User32.NewProc("SetForegroundWindow").Call(handle)
	s.start()
	return s, nil
}

// start shows the page in the window.
func (s *nativeWindow) start() {
	s.began = time.Now()
	if err := startWebView(s.create, s.handle, s.url, func(v *webView, err error) {
		if err != nil {
			s.fail(err)
			return
		}
		s.web = v
		v.fit(s.handle)
		v.focus()
	}, func() { post(s.handle, msgLost) }); err != nil {
		s.fail(err)
	}
	User32.NewProc("SetTimer").Call(uintptr(s.handle), 1, 30_000, 0)
}

// place puts the window in the middle of its screen, no larger than it.
func (s *nativeWindow) place() {
	const nearest, noZOrder = 2, 4
	info := struct {
		size       uint32
		full, work windows.Rect
		flags      uint32
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	screen, _, _ := User32.NewProc("MonitorFromWindow").Call(uintptr(s.handle), nearest)
	if ok, _, _ := User32.NewProc("GetMonitorInfoW").Call(screen, uintptr(unsafe.Pointer(&info))); ok == 0 {
		return
	}
	width, height := info.work.Right-info.work.Left, info.work.Bottom-info.work.Top
	w, h := min(scaled(s.handle, 1180), width), min(scaled(s.handle, 820), height)
	User32.NewProc("SetWindowPos").Call(uintptr(s.handle), 0, uintptr(info.work.Left+(width-w)/2), uintptr(info.work.Top+(height-h)/2), uintptr(w), uintptr(h), noZOrder)
}

// Show opens url in a window of the program while serve runs, and returns the
// error of serve. The window is closed at the end of serve, and closed is closed
// when the user closes the window: serve must then end by itself. Without
// WebView2, the page opens in Edge or in the default browser. The texts of the
// menus are for Macs.
func Show(url string, _ func(french bool) []string, serve func(closed <-chan struct{}) error) error {
	runtime.LockOSThread() // a window belongs to a thread
	defer runtime.UnlockOSThread()
	if hr, _, _ := ole32.NewProc("OleInitialize").Call(0); int32(hr) < 0 {
		return fmt.Errorf("cannot open the window: %w", syscall.Errno(uint32(hr)))
	}
	defer ole32.NewProc("OleUninitialize").Call()

	s, err := openNative(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "The page opens in a browser:", err)
		return showInBrowser(url, serve)
	}
	native.Store(uintptr(s.handle))
	ended, closed := make(chan error, 1), make(chan struct{})
	go func() {
		ended <- serve(closed)
		if w := native.Load(); w != 0 {
			post(windows.HWND(w), msgEnd)
		}
	}()
	// Each & is in the call itself, which keeps m at the same place: Go moves the
	// variables of a function when it needs more or less room.
	var m struct {
		window  windows.HWND
		message uint32
		w, l    uintptr
		time    uint32
		at      [2]int32
		private uint32
	}
	for {
		if r, _, _ := User32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			break
		}
		User32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		User32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
	native.Store(0)
	small.Store(false)
	shown = nil
	if s.err != nil { // the page was never shown
		fmt.Fprintln(os.Stderr, "The page opens in a browser:", s.err)
		if err := OpenWindow(url); err != nil {
			return fmt.Errorf("cannot open the window: %w", err)
		}
		return <-ended
	}
	close(closed)
	return <-ended
}

func showInBrowser(url string, serve func(closed <-chan struct{}) error) error {
	if err := OpenWindow(url); err != nil {
		return fmt.Errorf("cannot open the window: %w", err)
	}
	return serve(nil)
}

// post sends a message to a window without waiting, from any thread.
func post(window windows.HWND, msg uintptr) {
	User32.NewProc("PostMessageW").Call(uintptr(window), msg, 0, 0)
}

func destroy(window windows.HWND) { User32.NewProc("DestroyWindow").Call(uintptr(window)) }
