package serato

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// RemoveSteps prepares all the crates of target without some tracks.
func RemoveSteps(gone map[string]bool, target string) ([]Step, error) {
	return ChangeCrates(target, func(crate []byte) ([]byte, int, error) { return removeTracks(crate, gone) })
}

// ChangeCrates prepares the crates of target that change alters. It returns the
// new content of a crate, and the number of changes.
func ChangeCrates(target string, change func([]byte) ([]byte, int, error)) ([]Step, error) {
	files, err := os.ReadDir(target)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	var steps []Step
	for _, f := range files {
		name, ok := strings.CutSuffix(f.Name(), ".crate")
		if !ok {
			continue
		}
		s := Step{Action: Complete, Crate: name, Place: name, File: filepath.Join(target, f.Name())}
		old, err := os.ReadFile(s.File)
		if err != nil {
			return nil, err
		}
		data, n, err := change(old)
		if err != nil || n == 0 {
			continue // an unreadable crate is left alone
		}
		s.Data, s.Changed = data, n
		steps = append(steps, s)
	}
	return steps, nil
}
