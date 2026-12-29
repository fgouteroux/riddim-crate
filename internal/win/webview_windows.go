package win

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// WebView2 is the part of Edge that shows a page in the window of another
// program. It comes with Windows 11, and with most Windows 10. Its objects have
// their methods in the order of WebView2.h.
const (
	// ICoreWebView2Environment10
	envControllerOptions = 20
	envCreateController  = 21

	// ICoreWebView2ControllerOptions
	optionsSetPrivate = 6

	// ICoreWebView2Controller2
	controllerSetBounds     = 6
	controllerMoveFocus     = 12
	controllerWindowMoved   = 23
	controllerClose         = 24
	controllerView          = 25
	controllerSetBackground = 27

	// ICoreWebView2
	viewSettings             = 3
	viewNavigate             = 5
	viewOnNavigationStarting = 7
	viewOnProcessFailed      = 25
	viewExecuteScript        = 29
	viewReload               = 31
	viewOnNewWindow          = 44

	// ICoreWebView2Settings
	settingsSetStatusBar = 10
	settingsSetDevTools  = 12

	// arguments of the events
	navigationURI    = 3
	navigationCancel = 8
	newWindowHandled = 6
	failedKind       = 3
)

var (
	environment10 = windows.GUID{Data1: 0xEE0EB9DF, Data2: 0x6F12, Data3: 0x46CE, Data4: [8]byte{0xB5, 0x3F, 0x3F, 0x47, 0xB9, 0xC9, 0x28, 0xE0}}
	controller2   = windows.GUID{Data1: 0xC979903E, Data2: 0xD4CA, Data3: 0x4228, Data4: [8]byte{0x92, 0xEB, 0x47, 0xEE, 0x3F, 0xA9, 0x6E, 0xAB}}
)

// webViewError tells which step failed. The user only sees it in a terminal: the
// page then opens in a browser.
type webViewError struct {
	step string
	err  error
}

func (e webViewError) Error() string { return "WebView2, " + e.step + ": " + e.err.Error() }
func (e webViewError) Unwrap() error { return e.err }

const (
	errNoWebView = webViewMissing("WebView2 is not on this computer")
	errNoAnswer  = webViewMissing("WebView2 does not answer")
)

type webViewMissing string

func (e webViewMissing) Error() string { return string(e) }

// webViewOptions is an ICoreWebView2EnvironmentOptions, a COM object that
// WebView2 reads at its start: nothing is asked, but the oldest version that has
// private pages. The methods that write are never called.
var webViewOptions = func() *struct{ methods *[11]uintptr } {
	options := windows.GUID{Data1: 0x2FDE08A8, Data2: 0x1E9A, Data3: 0x4766, Data4: [8]byte{0x8C, 0x05, 0x95, 0xA9, 0xCE, 0xB9, 0xD1, 0xC5}}
	const oldest = "104.0.1293.44"
	text := func(s string) uintptr {
		return syscall.NewCallback(func(_ uintptr, out *uintptr) uintptr {
			const outOfMemory = 0x8007000E
			from, _ := windows.UTF16FromString(s)
			p, _, _ := ole32.NewProc("CoTaskMemAlloc").Call(uintptr(2 * len(from))) // WebView2 frees it
			if p == 0 {
				return outOfMemory
			}
			copy(unsafe.Slice(*(**uint16)(unsafe.Pointer(&p)), len(from)), from)
			*out = p
			return 0
		})
	}
	no := syscall.NewCallback(func(_ uintptr, out *int32) uintptr {
		*out = 0
		return 0
	})
	write := syscall.NewCallback(func(_, _ uintptr) uintptr { return 0 })
	empty := text("")
	return &struct{ methods *[11]uintptr }{&[11]uintptr{queryInterface(func(uintptr) windows.GUID { return options }), handlerMethods[comAddRef], handlerMethods[comRelease],
		empty, write, // arguments of the browser
		empty, write, // language
		text(oldest), write,
		no, write, // sign in with the account of Windows
	}}
}()

// eventToken receives the number of each event. It is not used, as they are never
// removed.
var eventToken int64

// webView is the page in our window. It is only used by the thread of the window.
type webView struct {
	controller, view *comObject
}

// webViewCreator finds WebView2 on this computer, and returns its function that
// starts it. This is what WebView2Loader.dll of Microsoft does: without that
// file, the program stays a single .exe.
func webViewCreator() (*windows.Proc, error) {
	const app = `SOFTWARE\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		key, err := registry.OpenKey(root, app, registry.QUERY_VALUE|registry.WOW64_32KEY)
		if err != nil {
			continue
		}
		dir, _, err := key.GetStringValue("EBWebView")
		key.Close()
		if err != nil || !filepath.IsAbs(dir) {
			continue
		}
		dll, err := windows.LoadDLL(filepath.Join(dir, "EBWebView", "x64", "EmbeddedBrowserWebView.dll"))
		if err != nil {
			continue
		}
		if create, err := dll.FindProc("CreateWebViewEnvironmentWithOptionsInternal"); err == nil {
			return create, nil
		}
	}
	return nil, errNoWebView
}

// webViewFolder is where WebView2 keeps its own files. The page is private, so
// neither its address nor what it holds is written there.
func webViewFolder() (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "RiddimCrate", "WebView2")
	return dir, os.MkdirAll(dir, 0o700)
}

// startWebView shows url in window. It returns at once: done is called later, by
// the messages of the window. lost is called if WebView2 stops.
func startWebView(create *windows.Proc, window windows.HWND, url string, done func(*webView, error), lost func()) error {
	folder, err := webViewFolder()
	if err != nil {
		return err
	}
	dir, err := windows.UTF16PtrFromString(folder)
	if err != nil {
		return err
	}
	fail := func(what string, err error) { done(nil, webViewError{what, err}) }

	withController := newHandler("{6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}", func(hr, object uintptr) {
		if int32(hr) < 0 || object == 0 {
			fail("window", syscall.Errno(uint32(hr)))
			return
		}
		v := &webView{controller: pointer(object)}
		v.controller.call(comAddRef)
		if err := v.open(window, url, lost); err != nil {
			fail("page", err)
			return
		}
		done(v, nil)
	})
	withEnvironment := newHandler("{4E8A3389-C9D8-4BD2-B6B5-124FEE6CC14D}", func(hr, object uintptr) {
		if int32(hr) < 0 || object == 0 {
			fail("start", syscall.Errno(uint32(hr)))
			return
		}
		var env, options *comObject
		if err := pointer(object).call(comQueryInterface, uintptr(unsafe.Pointer(&environment10)), uintptr(unsafe.Pointer(&env))); err != nil {
			fail("version", err)
			return
		}
		defer env.call(comRelease)
		if err := env.call(envControllerOptions, uintptr(unsafe.Pointer(&options))); err != nil {
			fail("options", err)
			return
		}
		defer options.call(comRelease)
		if err := options.call(optionsSetPrivate, 1); err != nil {
			fail("private window", err)
			return
		}
		if err := env.call(envCreateController, uintptr(window), uintptr(unsafe.Pointer(options)), withController); err != nil {
			fail("window", err)
		}
	})
	const newest, installed = 1, 0 // join a WebView2 that already runs; use the one of the computer
	if hr, _, _ := create.Call(newest, installed, uintptr(unsafe.Pointer(dir)), uintptr(unsafe.Pointer(webViewOptions)), withEnvironment); int32(hr) < 0 {
		return webViewError{"start", syscall.Errno(uint32(hr))}
	}
	return nil
}

func (v *webView) open(window windows.HWND, url string, lost func()) error {
	if err := v.controller.call(controllerView, uintptr(unsafe.Pointer(&v.view))); err != nil {
		return err
	}
	var c2 *comObject
	if v.controller.call(comQueryInterface, uintptr(unsafe.Pointer(&controller2)), uintptr(unsafe.Pointer(&c2))) == nil {
		c2.call(controllerSetBackground, 0xFF|darkR<<8|darkG<<16|darkB<<24) // no white flash
		c2.call(comRelease)
	}
	var settings *comObject
	if err := v.view.call(viewSettings, uintptr(unsafe.Pointer(&settings))); err != nil {
		return err
	}
	settings.call(settingsSetStatusBar, 0)
	settings.call(settingsSetDevTools, 0)
	settings.call(comRelease)

	// Only the page of the program is shown here.
	home := url[:strings.LastIndex(url, "/")+1]
	at := uintptr(unsafe.Pointer(&eventToken))
	if err := v.view.call(viewOnNavigationStarting, newHandler("{9ADBE429-F36D-432B-9DDC-F8881FBD76E3}", func(_, args uintptr) {
		var uri *uint16
		if pointer(args).call(navigationURI, uintptr(unsafe.Pointer(&uri))) != nil {
			return
		}
		defer windows.CoTaskMemFree(unsafe.Pointer(uri))
		if !strings.HasPrefix(windows.UTF16PtrToString(uri), home) {
			pointer(args).call(navigationCancel, 1)
		}
	}), at); err != nil {
		return err
	}
	if err := v.view.call(viewOnNewWindow, newHandler("{D4C185FE-C81C-4989-97AF-2D3FA7AB5651}", func(_, args uintptr) {
		pointer(args).call(newWindowHandled, 1)
	}), at); err != nil {
		return err
	}
	if err := v.view.call(viewOnProcessFailed, newHandler("{79E0AEA4-990B-42D9-AA1D-0FCC2E5BC7F1}", func(_, args uintptr) {
		const browser, page = 0, 1
		kind := int32(-1)
		pointer(args).call(failedKind, uintptr(unsafe.Pointer(&kind)))
		switch kind {
		case browser:
			lost()
		case page:
			v.view.call(viewReload)
		}
	}), at); err != nil {
		return err
	}
	v.fit(window)
	address, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return v.view.call(viewNavigate, uintptr(unsafe.Pointer(address)))
}

// fit gives the page the whole inside of the window.
func (v *webView) fit(window windows.HWND) {
	var r windows.Rect
	User32.NewProc("GetClientRect").Call(uintptr(window), uintptr(unsafe.Pointer(&r)))
	v.controller.call(controllerSetBounds, uintptr(unsafe.Pointer(&r)))
}

func (v *webView) focus() { v.controller.call(controllerMoveFocus, 0) }
func (v *webView) moved() { v.controller.call(controllerWindowMoved) }

// run gives the page a script, without waiting for its result.
func (v *webView) run(script string) {
	if s, err := windows.UTF16PtrFromString(script); err == nil {
		v.view.call(viewExecuteScript, uintptr(unsafe.Pointer(s)), 0)
	}
}

func (v *webView) close() {
	v.controller.call(controllerClose)
	v.view.call(comRelease)
	v.controller.call(comRelease)
}

// pointer is for the objects that COM gives to our handlers.
func pointer(object uintptr) *comObject { return *(**comObject)(unsafe.Pointer(&object)) }
