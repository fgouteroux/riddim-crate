package gui

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// french holds the French texts of the window: "ui" for those of the page,
// "messages" for those sent by the program.
//
//go:embed fr.json
var french []byte

// loadSettings returns the preferences as the page saved them, or an empty
// object if there are none or if they cannot be read.
func loadSettings(file string) json.RawMessage {
	data, err := os.ReadFile(file)
	var fields map[string]json.RawMessage
	if err != nil || json.Unmarshal(data, &fields) != nil || fields == nil {
		return json.RawMessage("{}")
	}
	return data
}

func (g *gui) saveSettings(req request) (any, error) {
	g.settingsLock.Lock()
	defer g.settingsLock.Unlock()
	var fields map[string]json.RawMessage
	if json.Unmarshal(req.Settings, &fields) != nil || fields == nil {
		return nil, errors.New("these settings cannot be saved")
	}
	if g.settings == "" {
		return nil, errors.New("Windows gives no folder for the settings")
	}
	if err := os.MkdirAll(filepath.Dir(g.settings), 0o755); err != nil {
		return nil, err
	}
	// the old file stays until the new one is complete
	tmp := g.settings + ".new"
	if err := os.WriteFile(tmp, req.Settings, 0o644); err != nil {
		return nil, err
	}
	err := os.Rename(tmp, g.settings)
	for i := 0; err != nil && i < 20; i++ { // refused while the file is being read
		time.Sleep(20 * time.Millisecond)
		err = os.Rename(tmp, g.settings)
	}
	return struct{}{}, err
}

// openLog shows the log in Notepad.
func (g *gui) openLog(request) (any, error) {
	if g.log == nil {
		return nil, errors.New("nothing is in the log yet")
	}
	if _, err := os.Stat(g.log.File); errors.Is(err, os.ErrNotExist) {
		return nil, errors.New("nothing is in the log yet")
	}
	dir, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(filepath.Join(dir, "notepad.exe"), g.log.File)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return struct{}{}, cmd.Process.Release()
}
