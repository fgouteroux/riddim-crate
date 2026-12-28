package job

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"riddim-crate/internal/serato"
)

// WithBackups returns a library whose backups go to the folder chosen in the
// settings, if there is one.
func WithBackups(l serato.Library, settings string) serato.Library {
	var s struct {
		Backups string `json:"backups"`
	}
	data, err := os.ReadFile(settings)
	if err == nil && json.Unmarshal(data, &s) == nil && filepath.IsAbs(s.Backups) {
		l.Backups = filepath.Clean(s.Backups)
	}
	return l
}

// CheckBackupFolder reports why backups of a library cannot go to a folder.
func CheckBackupFolder(l serato.Library, folder string) error {
	const separator = string(filepath.Separator)
	key := func(p string) string {
		return serato.PathKey(strings.TrimSuffix(filepath.Clean(p), separator) + separator)
	}
	for _, own := range []string{l.Serato, l.Database} {
		if strings.HasPrefix(key(folder), key(own)) {
			return errors.New("this folder belongs to Serato: choose another one for the backups")
		}
	}
	try, err := os.MkdirTemp(folder, "riddimcrate-")
	if err != nil {
		return errors.New("nothing can be written in this folder: choose another one for the backups")
	}
	return os.Remove(try)
}
