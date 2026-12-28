// RiddimCrate creates Serato crates and subcrates from a music folder.
// It never modifies audio files, and only removes those that the user chose.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"

	"riddim-crate/internal/about"
	"riddim-crate/internal/gui"
	"riddim-crate/internal/job"
	"riddim-crate/internal/serato"
	"riddim-crate/internal/win"
)

func main() {
	if isSetCommand(os.Args[1:]) {
		if err := setCommand(os.Args[1:], os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			os.Exit(1)
		}
		return
	}
	fromExplorer := win.OwnsConsole()
	o, err := parseArgs(os.Args[1:])

	// a folder dragged onto the program opens the window, to check before importing
	if err == nil && fromExplorer && o == (job.Options{Source: o.Source}) {
		o.GUI = true
	}
	if err == nil && o.GUI {
		if fromExplorer {
			win.CloseConsole()
		}
		if err := gui.Serve(o); err != nil {
			fmt.Fprintln(os.Stderr, "Error:", err)
			if fromExplorer {
				win.ShowError(err.Error())
			}
			os.Exit(1)
		}
		return
	}

	if fromExplorer {
		win.OpenConsole()
	}
	code := 0
	switch {
	case errors.Is(err, errHelp):
		fmt.Print(ownHelp(helpText))
	case errors.Is(err, errVersion):
		fmt.Printf("RiddimCrate %s, by %s, %s\nWebsite: %s\nCode:    %s\n", about.Version, about.Author, about.License, about.Site, about.Code)
	case err != nil:
		fmt.Fprintf(os.Stderr, "Error: %v\nFor help: %s -h\n", err, ownHelp(`.\RiddimCrate.exe`))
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
func run(o job.Options) error {
	live := o.Out == "" && !o.DryRun
	if live {
		if err := serato.CheckSeratoClosed(); err != nil {
			return err
		}
	}
	j, err := job.Prepare(o)
	if err != nil {
		return err
	}
	if !o.DryRun {
		backup, err := job.NewJournal(o.Out).Run("import folders", j, "music", o.Source)
		if backup != "" {
			fmt.Println("Backup:", backup)
		}
		if err != nil {
			return err
		}
	}

	var count [serato.Unreadable + 1]int
	for _, s := range j.Steps {
		count[s.Action]++
		name := s.Crate
		if s.Place != s.Crate {
			name += " [in Serato: " + strings.ReplaceAll(s.Place, "%%", " > ") + "]"
		}
		switch s.Action {
		case serato.Create:
			fmt.Printf("new        %s (%d tracks)\n", name, s.Added)
		case serato.Complete:
			fmt.Printf("updated    %s (+%d tracks)\n", name, s.Added)
		case serato.Unchanged:
			fmt.Printf("unchanged  %s\n", name)
		case serato.Empty:
			fmt.Printf("empty      %s\n", s.Crate)
		case serato.Unreadable:
			fmt.Printf("UNREADABLE %s (not modified)\n", s.Crate)
		}
	}
	if o.DryRun {
		fmt.Println("Dry run: nothing was written.")
	}
	fmt.Printf("Total: %d new, %d updated, %d unchanged, %d empty, %d unreadable\n",
		count[serato.Create], count[serato.Complete], count[serato.Unchanged], count[serato.Empty], count[serato.Unreadable])
	if count[serato.Unchanged] > 0 && !o.Update {
		fmt.Println("Existing crates were left untouched. Use -update to add new tracks to them.")
	}
	if live && o.Open {
		if err := serato.OpenSerato(); err != nil {
			return fmt.Errorf("the crates are saved, but Serato did not open: %w", err)
		}
		fmt.Println("Opening Serato. To get BPMs and keys: right-click the crate, then Analyze Files.")
	}
	return nil
}
