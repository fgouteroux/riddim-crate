package win

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	ole32    = windows.NewLazySystemDLL("ole32.dll")
)

// OwnsConsole reports whether the program was started from Explorer and not from
// a terminal: it is alone in its console. Since Windows 11 24H2 it has none, as
// asked in tools/resources, nor anywhere to write.
func OwnsConsole() bool {
	if page, _, _ := kernel32.NewProc("GetConsoleCP").Call(); page == 0 {
		out, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
		return err != nil || out == 0
	}
	var pids [2]uint32
	n, _, _ := kernel32.NewProc("GetConsoleProcessList").
		Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

func CloseConsole() {
	kernel32.NewProc("FreeConsole").Call()
}

// OpenConsole gives the program a console to write in, if it has none.
func OpenConsole() {
	if ok, _, _ := kernel32.NewProc("AllocConsole").Call(); ok == 0 {
		return // it has one
	}
	if out, err := os.OpenFile("CONOUT$", os.O_RDWR, 0); err == nil {
		os.Stdout, os.Stderr = out, out
	}
	if in, err := os.OpenFile("CONIN$", os.O_RDWR, 0); err == nil {
		os.Stdin = in
	}
}

func ShowError(msg string) {
	text, err := windows.UTF16PtrFromString(msg)
	if err != nil {
		return
	}
	title, _ := windows.UTF16PtrFromString("RiddimCrate")
	windows.MessageBox(0, text, title, windows.MB_ICONERROR)
}

// CanDrag tells whether a track can be dragged to another program.
func CanDrag() bool { return true }

// OpenWindow shows url in a private Edge window without tabs or address bar, so
// that it stays out of the history, or in the default browser if Edge is missing.
// It is for a computer without WebView2.
func OpenWindow(url string) error {
	for _, id := range []*windows.KNOWNFOLDERID{windows.FOLDERID_ProgramFilesX86, windows.FOLDERID_ProgramFiles} {
		dir, err := windows.KnownFolderPath(id, 0)
		if err != nil {
			continue
		}
		edge := filepath.Join(dir, "Microsoft", "Edge", "Application", "msedge.exe")
		if _, err := os.Stat(edge); err != nil {
			continue
		}
		cmd := exec.Command(edge, "--inprivate", "--app="+url, "--window-size=1180,820")
		if err := cmd.Start(); err == nil {
			return cmd.Process.Release()
		}
	}
	return OpenPage(url)
}

// OpenText shows a text file in Notepad.
func OpenText(file string) error {
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(dir, "notepad.exe"), file)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

// OpenPage shows url in the default browser.
func OpenPage(url string) error {
	verb, _ := windows.UTF16PtrFromString("open")
	target, err := windows.UTF16PtrFromString(url)
	if err != nil {
		return err
	}
	return windows.ShellExecute(0, verb, target, nil, nil, windows.SW_SHOWNORMAL)
}

const (
	// IFileDialog
	dialogShow       = 3
	dialogSetOptions = 9
	dialogGetOptions = 10
	dialogSetTitle   = 17
	dialogGetResult  = 20

	// IShellItem
	itemGetDisplayName = 5

	pickFolders     = 0x20
	forceFileSystem = 0x40
	fileSystemPath  = 0x80058000
	errCancelled    = syscall.Errno(0x800704C7)
)

// ownWindow returns the window of the program, or that of Edge if it shows our
// page and is the active one. As the owner of the folder dialog, it keeps the
// dialog in front. Another program's window must not be used: it would be
// blocked while the dialog is open.
func ownWindow() windows.HWND {
	if w := native.Load(); w != 0 {
		return windows.HWND(w)
	}
	w := windows.GetForegroundWindow()
	var title [64]uint16
	windows.NewLazySystemDLL("user32.dll").NewProc("GetWindowTextW").
		Call(uintptr(w), uintptr(unsafe.Pointer(&title[0])), uintptr(len(title)))
	if strings.HasPrefix(windows.UTF16ToString(title[:]), "RiddimCrate") { // title in ui.html
		return w
	}
	return 0
}

// PickFolder shows the Windows folder dialog. It returns "" if it is cancelled.
func PickFolder(text string) (string, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && !errors.Is(err, syscall.Errno(1)) {
		return "", fmt.Errorf("cannot open the folder dialog: %w", err)
	}
	defer windows.CoUninitialize()

	class, err := windows.GUIDFromString("{DC1C5A9C-E88A-4DDE-A5A1-60F82A20AEF7}") // FileOpenDialog
	if err != nil {
		return "", err
	}
	iface, err := windows.GUIDFromString("{D57C7288-D4AD-4768-BE02-9D969532D960}") // IFileOpenDialog
	if err != nil {
		return "", err
	}
	var dialog *comObject
	const inProcess = 1
	hr, _, _ := ole32.NewProc("CoCreateInstance").Call(
		uintptr(unsafe.Pointer(&class)), 0, inProcess,
		uintptr(unsafe.Pointer(&iface)), uintptr(unsafe.Pointer(&dialog)))
	if int32(hr) < 0 || dialog == nil {
		return "", fmt.Errorf("cannot open the folder dialog: %w", syscall.Errno(uint32(hr)))
	}
	defer dialog.call(comRelease)

	var flags uint32
	if err := dialog.call(dialogGetOptions, uintptr(unsafe.Pointer(&flags))); err != nil {
		return "", err
	}
	if err := dialog.call(dialogSetOptions, uintptr(flags|pickFolders|forceFileSystem)); err != nil {
		return "", err
	}
	title, _ := windows.UTF16PtrFromString(text)
	dialog.call(dialogSetTitle, uintptr(unsafe.Pointer(title)))

	if err := dialog.call(dialogShow, uintptr(ownWindow())); errors.Is(err, errCancelled) {
		return "", nil
	} else if err != nil {
		return "", err
	}
	var item *comObject
	if err := dialog.call(dialogGetResult, uintptr(unsafe.Pointer(&item))); err != nil {
		return "", err
	}
	defer item.call(comRelease)
	var path *uint16
	if err := item.call(itemGetDisplayName, fileSystemPath, uintptr(unsafe.Pointer(&path))); err != nil {
		return "", err
	}
	defer windows.CoTaskMemFree(unsafe.Pointer(path))
	return windows.UTF16PtrToString(path), nil
}

var User32 = windows.NewLazySystemDLL("user32.dll")
