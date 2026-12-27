package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

const helpText = `RiddimCrate: creates Serato crates and subcrates from your music folders.
Your audio files are never modified. Only the Problems and Duplicates
tabs can remove some: those you check go to the Recycle Bin, after you confirm.

USAGE
  .\RiddimCrate.exe
  Opens the window. You can also double-click RiddimCrate.exe,
  or drag a music folder onto it.

  .\RiddimCrate.exe [options] "music folder"

  Imports from the command line. Options can go before or after the folder.

OPTIONS
  -update        add new tracks to crates that already exist
                 (without it, existing crates are left untouched)
  -dry-run       show what would be done, without writing anything
  -open          open Serato when finished, so you can analyze the BPMs
                 (no effect with -dry-run or -out)
  -recreate      ignore the crates that you moved or renamed in Serato, and
                 create them again in their first place
  -name "NAME"   name of the main crate (default: the folder name)
  -out "FOLDER"  write the crates to this folder instead of Serato, for testing
  -gui           open the window on this folder (works with -name and -out)
  -h, -help      show this help

EXAMPLES
  See what would be done, risk-free:
    .\RiddimCrate.exe -dry-run "E:\Music\REGGAE"

  Import, or update after adding tracks:
    .\RiddimCrate.exe -update "E:\Music\REGGAE"

  Import under another name, then open Serato:
    .\RiddimCrate.exe -update -open -name "Warm up" "E:\Music\REGGAE"

GOOD TO KNOW
  - Close Serato before importing.
  - Your library is backed up to your Music folder before anything is written.
  - A crate contains the tracks of its folder and all its subfolders.
  - Tracks are never removed from a crate, except from the "Auto - ..." crates
    made by the window, whose content is replaced each time.
  - A crate that you moved or renamed in Serato is recognized by its tracks,
    and updated where it is.
  - Everything that is changed or removed is written with its date and time in
    %APPDATA%\RiddimCrate\riddimcrate-log.txt. With -out, the log is in that folder.
  - To go back to a backup, use the Restore tab of the window.
  - To get BPMs in Serato: right-click the crate, then Analyze Files.
`

type options struct {
	source string
	name   string
	out    string
	update bool
	dryRun bool
	open   bool
	gui    bool

	recreate bool // ignore the crates moved in Serato
}

// errHelp means that help was requested.
var errHelp = errors.New("help requested")

func parseArgs(args []string) (options, error) {
	var o options
	if len(args) == 0 {
		return options{gui: true}, nil
	}
	fs := flag.NewFlagSet("RiddimCrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard) // main prints the messages
	fs.Usage = func() {}
	fs.StringVar(&o.name, "name", "", "")
	fs.StringVar(&o.out, "out", "", "")
	fs.BoolVar(&o.update, "update", false, "")
	fs.BoolVar(&o.dryRun, "dry-run", false, "")
	fs.BoolVar(&o.open, "open", false, "")
	fs.BoolVar(&o.gui, "gui", false, "")
	fs.BoolVar(&o.recreate, "recreate", false, "")

	// flag stops at the first argument that is not an option: resume after it
	// to accept options placed after the folder.
	var folders []string
	for rest := args; len(rest) > 0; {
		if err := fs.Parse(rest); err != nil {
			return o, friendlyError(err)
		}
		rest = fs.Args()
		if len(rest) > 0 {
			folders = append(folders, rest[0])
			rest = rest[1:]
		}
	}

	switch len(folders) {
	case 0:
		if o.gui {
			return o, nil
		}
		return o, errors.New("the music folder is missing")
	case 1:
		o.source = folders[0]
	default:
		return o, fmt.Errorf("one folder at a time, got %d: %s\n"+
			"If the path contains spaces, put it in quotes", len(folders), strings.Join(folders, " | "))
	}
	// "E:\Music\": Windows reads \" as a quote and adds it to the path
	o.source = strings.TrimSuffix(o.source, `"`)
	if strings.Contains(o.source, `"`) {
		return o, errors.New(`remove the \ at the end of the folder: "E:\Music", not "E:\Music\"`)
	}
	return o, nil
}

func friendlyError(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return errHelp
	}
	msg := err.Error()
	if s, ok := strings.CutPrefix(msg, "flag provided but not defined: "); ok {
		return fmt.Errorf("unknown option: %s", s)
	}
	if s, ok := strings.CutPrefix(msg, "flag needs an argument: "); ok {
		return fmt.Errorf("missing value after %s", s)
	}
	return fmt.Errorf("invalid option: %w", err)
}
