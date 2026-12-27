package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// job is an import that is ready to run. The command line and the window
// both go through it.
type job struct {
	target string
	lib    library
	live   bool // writes to the Serato library, not to a test folder
	steps  []step
}

// prepare scans the music and works out what to do, without writing anything.
func prepare(o options) (job, error) {
	var j job
	source, volume, err := checkSource(o.source)
	if err != nil {
		return j, err
	}
	name := strings.TrimSpace(o.name)
	if name == "" {
		name = filepath.Base(source)
	}
	if strings.ContainsAny(name, `\/:*?"<>|`) {
		return j, errors.New(`invalid crate name: it cannot contain \ / : * ? " < > |`)
	}

	if j, err = destination(volume, o.out); err != nil {
		return j, err
	}
	// another name for the main crate asks for a separate set of crates, unless
	// it is already there
	follow := !o.recreate
	if follow && strings.TrimSpace(o.name) != "" {
		if _, err := os.Stat(filepath.Join(j.target, name+".crate")); err != nil {
			follow = false
		}
	}
	folders, err := scan(source, name)
	if err != nil {
		return j, err
	}
	if follow {
		if err := locate(folders, j.target); err != nil {
			return j, err
		}
	}
	j.steps, err = plan(folders, j.target, o.update)
	return j, err
}

// checkSource returns the full path of a music folder and its drive.
func checkSource(folder string) (source, volume string, err error) {
	if source, err = filepath.Abs(folder); err != nil {
		return "", "", err
	}
	if info, err := os.Stat(source); err != nil {
		return "", "", fmt.Errorf("folder not found: %s", source)
	} else if !info.IsDir() {
		return "", "", fmt.Errorf("%s is not a folder", source)
	}
	if volume = filepath.VolumeName(source); len(volume) != 2 {
		return "", "", errors.New("the music must be on a drive with a letter (C:, E:...)")
	}
	return source, volume, nil
}

// destination returns a job that writes to out, or to the Serato library of
// the drive if out is empty.
func destination(volume, out string) (job, error) {
	j := job{target: out, live: out == ""}
	if j.live {
		var err error
		if j.lib, err = findLibrary(volume); err != nil {
			return j, err
		}
		j.target = filepath.Join(j.lib.serato, "Subcrates")
	}
	return j, nil
}

// execute backs up the library, then writes the crates. It returns the backup
// folder, or "" if there was nothing to back up. What it does is added to e.
func (j job) execute(e *entry) (string, error) {
	writes := 0
	for _, s := range j.steps {
		if s.data != nil {
			writes++
		}
	}
	if writes == 0 {
		return "", nil
	}
	backup := ""
	if j.live {
		if err := checkSeratoClosed(); err != nil {
			return "", err
		}
		var err error
		if backup, err = j.lib.backup(); err != nil {
			return "", fmt.Errorf("backup failed, nothing was changed: %w", err)
		}
		e.add("library backed up", "to", backup)
	}
	if err := os.MkdirAll(j.target, 0o755); err != nil {
		return backup, err
	}
	for _, s := range j.steps {
		if s.data == nil {
			continue
		}
		if err := s.write(); err != nil {
			return backup, fmt.Errorf("import stopped at %s: %w", s.crate, err)
		}
		event := "crate updated"
		if s.action == create {
			event = "crate created"
		}
		if s.changed > 0 {
			e.add(event, "crate", s.place, "tracks changed", s.changed)
		} else {
			e.add(event, "crate", s.place, "tracks added", s.added)
		}
	}
	return backup, nil
}
