package main

import "strings"

// ownHelp returns a text of the help, which is written for Windows, for a Mac.
func ownHelp(text string) string {
	return strings.NewReplacer(
		"You can also double-click RiddimCrate.exe,\n  or drag a music folder onto it.", "You can also double-click RiddimCrate.app,\n  or drag a music folder onto it.",
		`.\RiddimCrate.exe`, "./RiddimCrate",
		`"E:\Music\REGGAE"`, `"/Volumes/NAME/Music/REGGAE"`,
		"Recycle Bin", "Trash",
		`%APPDATA%\RiddimCrate\riddimcrate-log.txt`, `~/Library/Application Support/RiddimCrate/riddimcrate-log.txt`,
	).Replace(text)
}

// cleanFolder reads a folder of the command line. A quote is part of its name,
// such as in 7" singles.
func cleanFolder(folder string) (string, error) { return folder, nil }
