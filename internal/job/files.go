package job

import (
	"os"
	"path/filepath"
)

// SettingsFile returns where the preferences are kept. In test mode, those of
// the user are left alone.
func SettingsFile(out string) string {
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
	if Exists(folder) || !Exists(old) {
		return folder
	}
	if os.Rename(old, folder) != nil {
		return old // in use: the next start will do it
	}
	return folder
}

func Exists(file string) bool {
	_, err := os.Stat(file)
	return err == nil
}
