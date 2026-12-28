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

// OwnsConsole reports whether the program is alone in its console, meaning it
// was started from Explorer and not from a terminal.
func OwnsConsole() bool {
	var pids [2]uint32
	n, _, _ := kernel32.NewProc("GetConsoleProcessList").
		Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
	return n == 1
}

func CloseConsole() {
	kernel32.NewProc("FreeConsole").Call()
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

// Show opens url in a window, and returns when serve does. The texts of the
// menus are for Macs.
func Show(url string, _ func(french bool) []string, serve func(closed <-chan struct{}) error) error {
	if err := OpenWindow(url); err != nil {
		return fmt.Errorf("cannot open the window: %w", err)
	}
	return serve(nil)
}

// OpenWindow shows url in a private Edge window without tabs or address bar, so
// that it stays out of the history, or in the default browser if Edge is missing.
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

// comObject is a Windows COM object: a pointer to its table of methods.
type comObject struct {
	methods *[32]uintptr
}

func (c *comObject) call(method int, args ...uintptr) error {
	args = append([]uintptr{uintptr(unsafe.Pointer(c))}, args...)
	hr, _, _ := syscall.SyscallN(c.methods[method], args...)
	if int32(hr) < 0 {
		return syscall.Errno(uint32(hr))
	}
	return nil
}

const (
	comRelease = 2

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

// ownWindow returns our window if it is the active one. As the owner of the
// folder dialog, it keeps the dialog in front. Another program's window must
// not be used: it would be blocked while the dialog is open.
func ownWindow() windows.HWND {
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
