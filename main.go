// RiddimCrate creates Serato crates and subcrates from a music folder.
// It never modifies audio files, and only removes those that the user chose.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
)

func main() {
	fromExplorer := ownsConsole()
	o, err := parseArgs(os.Args[1:])

	// a folder dragged onto the program opens the window, to check before importing
	if err == nil && fromExplorer && o == (options{source: o.source}) {
		o.gui = true
	}
	if err == nil && o.gui {
		if fromExplorer {
			closeConsole()
		}
		if err := serveGUI(o); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			if fromExplorer {
				showError(err.Error())
			}
			os.Exit(1)
		}
		return
	}

	code := 0
	switch {
	case errors.Is(err, errHelp):
		fmt.Print(helpText)
	case err != nil:
		fmt.Fprintf(os.Stderr, "Error: %v\nFor help: .\\RiddimCrate.exe -h\n", err)
		code = 2
	default:
		if err := run(o); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			code = 1
		}
	}
	if fromExplorer { // leave time to read
		fmt.Print("\nPress Enter to close.")
		bufio.NewReader(os.Stdin).ReadString('\n')
	}
	os.Exit(code)
}

// run does an import from the command line.
func run(o options) error {
	live := o.out == "" && !o.dryRun
	if live {
		if err := checkSeratoClosed(); err != nil {
			return err
		}
	}
	j, err := prepare(o)
	if err != nil {
		return err
	}
	if !o.dryRun {
		backup, err := newJournal(o.out).run("import folders", j, "music", o.source)
		if backup != "" {
			fmt.Println("Backup:", backup)
		}
		if err != nil {
			return err
		}
	}

	var count [unreadable + 1]int
	for _, s := range j.steps {
		count[s.action]++
		name := s.crate
		if s.place != s.crate {
			name += " [in Serato: " + strings.ReplaceAll(s.place, "%%", " > ") + "]"
		}
		switch s.action {
		case create:
			fmt.Printf("new        %s (%d tracks)\n", name, s.added)
		case complete:
			fmt.Printf("updated    %s (+%d tracks)\n", name, s.added)
		case unchanged:
			fmt.Printf("unchanged  %s\n", name)
		case empty:
			fmt.Printf("empty      %s\n", s.crate)
		case unreadable:
			fmt.Printf("UNREADABLE %s (not modified)\n", s.crate)
		}
	}
	if o.dryRun {
		fmt.Println("Dry run: nothing was written.")
	}
	fmt.Printf("Total: %d new, %d updated, %d unchanged, %d empty, %d unreadable\n",
		count[create], count[complete], count[unchanged], count[empty], count[unreadable])
	if count[unchanged] > 0 && !o.update {
		fmt.Println("Existing crates were left untouched. Use -update to add new tracks to them.")
	}
	if live && o.open {
		if err := openSerato(); err != nil {
			return fmt.Errorf("the crates are saved, but Serato did not open: %w", err)
		}
		fmt.Println("Opening Serato. To get BPMs and keys: right-click the crate, then Analyze Files.")
	}
	return nil
}
