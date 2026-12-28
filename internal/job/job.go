// Package job runs what changes something, with a backup first and a line in the
// log for each change. The command line and the window both go through it.
package job

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"riddim-crate/internal/disk"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

// Job is an import that is ready to run. The command line and the window
// both go through it.
type Job struct {
	Target string
	lib    serato.Library
	live   bool // writes to the Serato library, not to a test folder
	Steps  []serato.Step
}

// Prepare scans the music and works out what to do, without writing anything.
func Prepare(o Options) (Job, error) {
	var j Job
	source, volume, err := win.CheckSource(o.Source)
	if err != nil {
		return j, err
	}
	name := strings.TrimSpace(o.Name)
	if name == "" {
		name = filepath.Base(source)
	}
	if strings.ContainsAny(name, `\/:*?"<>|`) {
		return j, errors.New(`invalid crate name: it cannot contain \ / : * ? " < > |`)
	}

	if j, err = Destination(volume, o.Out); err != nil {
		return j, err
	}
	// another name for the main crate asks for a separate set of crates, unless
	// it is already there
	follow := !o.Recreate
	if follow && strings.TrimSpace(o.Name) != "" {
		if _, err := os.Stat(filepath.Join(j.Target, name+".crate")); err != nil {
			follow = false
		}
	}
	folders, err := serato.Scan(source, name)
	if err != nil {
		return j, err
	}
	if follow {
		if err := serato.Locate(folders, j.Target); err != nil {
			return j, err
		}
	}
	j.Steps, err = serato.Plan(folders, j.Target, o.Update)
	return j, err
}

// Destination returns a job that writes to out, or to the Serato library of
// the drive if out is empty.
func Destination(volume, out string) (Job, error) {
	j := Job{Target: out, live: out == ""}
	if j.live {
		var err error
		if j.lib, err = serato.FindLibrary(volume); err != nil {
			return j, err
		}
		j.lib = WithBackups(j.lib, SettingsFile(""))
		j.Target = filepath.Join(j.lib.Serato, "Subcrates")
	}
	return j, nil
}

// Execute backs up the library, then writes the crates. It returns the backup
// folder, or "" if there was nothing to back up. What it does is added to e.
func (j Job) Execute(e *entry) (string, error) {
	writes := 0
	for _, s := range j.Steps {
		if s.Data != nil {
			writes++
		}
	}
	if writes == 0 {
		return "", nil
	}
	backup := ""
	if j.live {
		if err := serato.CheckSeratoClosed(); err != nil {
			return "", err
		}
		var err error
		if backup, err = j.lib.Backup(); err != nil {
			return "", fmt.Errorf("backup failed, nothing was changed: %w", err)
		}
		e.Add("library backed up", "to", backup)
	}
	if err := disk.MakeFolder(j.Target); err != nil {
		return backup, err
	}
	for _, s := range j.Steps {
		if s.Data == nil {
			continue
		}
		if err := s.Write(); err != nil {
			return backup, fmt.Errorf("import stopped at %s: %w", s.Crate, err)
		}
		event := "crate updated"
		if s.Action == serato.Create {
			event = "crate created"
		}
		if s.Changed > 0 {
			e.Add(event, "crate", s.Place, "tracks changed", s.Changed)
		} else {
			e.Add(event, "crate", s.Place, "tracks added", s.Added)
		}
	}
	return backup, nil
}

// Options are the choices made on the command line, or in the window.
type Options struct {
	Source string
	Name   string
	Out    string
	Update bool
	DryRun bool
	Open   bool
	GUI    bool

	Recreate bool // ignore the crates moved in Serato
}
