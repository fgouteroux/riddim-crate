package win

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// OwnsConsole is for Windows, where a double click opens a console.
func OwnsConsole() bool { return false }

func CloseConsole() {}

func ShowError(msg string) { fmt.Fprintln(os.Stderr, msg) }

// OpenWindow shows url in a private Chrome window without tabs or address bar,
// so that it stays out of the history, or in the default browser if Chrome is
// missing.
func OpenWindow(url string) error {
	folders := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		folders = append(folders, filepath.Join(home, "Applications"))
	}
	for _, dir := range folders {
		chrome := filepath.Join(dir, "Google Chrome.app")
		if _, err := os.Stat(chrome); err != nil {
			continue
		}
		if open(chromeWindow(chrome, url)...) == nil {
			return nil
		}
	}
	return OpenPage(url)
}

// chromeWindow returns what to give to open. A Chrome that was never started on
// this account would first show its welcome window, which offers to make it the
// default browser, and would not show the page until it is answered.
func chromeWindow(chrome, url string) []string {
	return []string{"-n", "-a", chrome, "--args", "--no-first-run", "--no-default-browser-check", "--incognito", "--app=" + url, "--window-size=1180,820"}
}

// OpenPage shows url in the default browser.
func OpenPage(url string) error { return open(url) }

// OpenText shows a text file in the usual text editor.
func OpenText(file string) error { return open("-t", file) }

const folderScript = `
on run argv
	activate
	try
		return POSIX path of (choose folder with prompt (item 1 of argv))
	on error number -128
		return ""
	end try
end run`

// PickFolder shows the folder dialog of macOS. It returns "" if it is cancelled.
func PickFolder(text string) (string, error) {
	cmd := exec.Command("/usr/bin/osascript", "-e", folderScript, text)
	var failed strings.Builder
	cmd.Stderr = &failed
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("cannot open the folder dialog: %s", firstLine([]byte(failed.String()), err))
	}
	return pickedFolder(string(out)), nil
}

// pickedFolder leaves out the end of the line, and the / that macOS adds.
func pickedFolder(answer string) string {
	path := strings.TrimSuffix(answer, "\n")
	if path == "/" {
		return path
	}
	return strings.TrimSuffix(path, "/")
}

var errNotOnMac = errors.New("this is not available on Mac")

// DragFile is only for Windows.
func DragFile(string) (bool, error) { return false, errNotOnMac }

// MiniWindow is only for Windows.
type MiniWindow struct{}

// Set does nothing when the window is to be put back as it was.
func (m *MiniWindow) Set(on bool, _ Place) error {
	if on {
		return errNotOnMac
	}
	return nil
}
