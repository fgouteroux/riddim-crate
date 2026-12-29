package win

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const testPage = `<!DOCTYPE html><title>test</title><body style="margin:0;height:100vh;background:#141517">
<script>
const say = (what, body) => fetch('/' + what, { method: 'POST', body: String(body) });
let down = false;
onpointerdown = e => { down = true; document.body.setPointerCapture(e.pointerId); say('down', ''); };
onpointermove = e => { if (down) { down = false; say('drag', ''); } };
setInterval(() => { if (window.miniPlace) say('place', JSON.stringify(miniPlace)); }, 100);
location.href = 'https://example.com/';
setTimeout(() => say('ready', innerWidth), 500);
</script>`

// The page is shown in the window of the program, becomes small, gives a file to
// another window, and the program knows when the user closes it.
func TestNativeWindow(t *testing.T) {
	if _, err := webViewCreator(); err != nil {
		t.Skip(err)
	}
	said := map[string]chan string{"ready": nil, "down": nil, "drag": nil, "place": nil}
	for k := range said {
		said[k] = make(chan string, 100)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c := said[strings.TrimPrefix(r.URL.Path, "/")]; c != nil && r.Method == "POST" {
			body, _ := io.ReadAll(r.Body)
			select {
			case c <- string(body):
			default:
			}
			return
		}
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, testPage)
	}))
	defer srv.Close()
	wait := func(what string) (string, error) {
		select {
		case s := <-said[what]:
			return s, nil
		case <-time.After(40 * time.Second):
			return "", fmt.Errorf("the page did not say %q", what)
		}
	}

	file := filepath.Join(t.TempDir(), "Été.mp3")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	refused = func(id windows.GUID) { t.Log("refused:", id) }
	defer func() { refused = nil }()
	// Go moves the variables of the functions when it frees memory, as after a
	// large analysis: the window must not notice.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		for {
			select {
			case <-stop:
				return
			case <-time.After(time.Millisecond):
				runtime.GC()
			}
		}
	}()
	duringMessage = func() { deep(200) }
	defer func() { duringMessage = nil }()
	err := Show(srv.URL+"/", nil, func(closed <-chan struct{}) error {
		width, err := wait("ready") // it also tried to leave the page
		if err != nil {
			return err
		}
		w := native.Load()
		if w == 0 {
			return errors.New("the page is not in the window of the program")
		}
		t.Log("width of the page:", width)

		var m MiniWindow
		if err := m.Set(true, Place{100, 100, 400, 300}); err != nil {
			return err
		}
		place, err := wait("place")
		if err != nil {
			return err
		}
		if place != `{"x":100,"y":100,"w":400,"h":300}` {
			t.Error("small window:", place)
		}
		const style, topMost = ^uintptr(19), 8
		if s, _, _ := User32.NewProc("GetWindowLongPtrW").Call(w, style); s&topMost == 0 {
			t.Error("the small window is not above the others")
		}

		if err := dragOut(t, file, wait); err != nil {
			t.Error("drag:", err)
		}

		if err := m.Set(false, Place{}); err != nil {
			return err
		}
		var r windows.Rect
		User32.NewProc("GetWindowRect").Call(w, uintptr(unsafe.Pointer(&r)))
		if r.Right-r.Left < 600 {
			t.Errorf("not large again: %+v", r)
		}
		post(windows.HWND(w), msgClose)
		select {
		case <-closed:
			return nil
		case <-time.After(10 * time.Second):
			return errors.New("the end of the window was not told")
		}
	})
	if err != nil {
		t.Error(err)
	}
}

// deep needs more room than a goroutine has at first, and gives it back.
func deep(n int) byte {
	var room [512]byte
	room[n%len(room)] = byte(n)
	if n > 0 {
		room[0] += deep(n - 1)
	}
	return room[0] + room[n%len(room)]
}

// dragOut moves the mouse from the page to a window that takes files.
func dragOut(t *testing.T, file string, wait func(string) (string, error)) error {
	got, ready := make(chan string, 1), make(chan uintptr, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		const popup, topMost, acceptFiles, visible = 0x80000000, 8, 16, 0x10000000
		class, _ := windows.UTF16PtrFromString("STATIC")
		w, _, _ := User32.NewProc("CreateWindowExW").Call(topMost|acceptFiles, uintptr(unsafe.Pointer(class)), 0, popup|visible, 600, 100, 200, 200, 0, 0, 0, 0)
		ready <- w
		var m [6]uintptr // MSG
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			for {
				if ok, _, _ := User32.NewProc("PeekMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1); ok == 0 {
					break
				}
				const dropFiles = 0x233
				if uint32(m[1]) == dropFiles {
					var name [1024]uint16
					shell32.NewProc("DragQueryFileW").Call(m[2], 0, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
					got <- windows.UTF16ToString(name[:])
					destroy(windows.HWND(w))
					return
				}
				User32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
			}
		}
		destroy(windows.HWND(w))
	}()
	if <-ready == 0 {
		return errors.New("no window to drop on")
	}
	mouse := func(x, y, event uintptr) {
		User32.NewProc("SetCursorPos").Call(x, y)
		User32.NewProc("mouse_event").Call(event, 0, 0, 0, 0)
		time.Sleep(100 * time.Millisecond)
	}
	const move, press, release = 1, 2, 4
	time.Sleep(500 * time.Millisecond)
	mouse(300, 250, move)
	mouse(300, 250, press)
	defer mouse(700, 200, release)
	if _, err := wait("down"); err != nil {
		return err
	}
	mouse(320, 260, move)
	if _, err := wait("drag"); err != nil {
		return err
	}
	type result struct {
		dropped bool
		err     error
	}
	done := make(chan result, 1)
	go func() {
		ok, err := DragFile(file)
		done <- result{ok, err}
	}()
	time.Sleep(500 * time.Millisecond)
	for x := uintptr(350); x <= 700; x += 50 {
		mouse(x, 200, move)
	}
	mouse(700, 200, release)
	select {
	case r := <-done:
		if r.err != nil || !r.dropped {
			return fmt.Errorf("dropped %t, %v", r.dropped, r.err)
		}
	case <-time.After(10 * time.Second):
		return errors.New("the drag did not end")
	}
	select {
	case name := <-got:
		if filepath.Base(name) != filepath.Base(file) {
			return fmt.Errorf("received %q", name)
		}
	case <-time.After(5 * time.Second):
		return errors.New("nothing was received")
	}
	return nil
}
