package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

// french holds the French texts of the window: "ui" for those of the page,
// "messages" for those sent by the program.
//
//go:embed fr.json
var french []byte

// settingsFile returns where the preferences are kept. In test mode, those of
// the user are left alone.
func settingsFile(out string) string {
	if out != "" {
		return filepath.Join(out, "riddimcrate-settings.json")
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(ownFolder(dir), "settings.json")
}

// ownFolder returns the folder of the program. It was called CrateMate until
// December 2026: its preferences and its log are taken over.
func ownFolder(parent string) string {
	folder, old := filepath.Join(parent, "RiddimCrate"), filepath.Join(parent, "CrateMate")
	if exists(folder) || !exists(old) {
		return folder
	}
	if os.Rename(old, folder) != nil {
		return old // in use: the next start will do it
	}
	return folder
}

func exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}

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
	return struct{}{}, os.Rename(tmp, g.settings)
}
