package main

import (
	"errors"
	"strings"
)

// ownHelp returns a text of the help for this system.
func ownHelp(text string) string { return text }

// cleanFolder reads a folder of the command line. "E:\Music\": Windows reads \"
// as a quote and adds it to the path.
func cleanFolder(folder string) (string, error) {
	folder = strings.TrimSuffix(folder, `"`)
	if strings.Contains(folder, `"`) {
		return folder, errors.New(`remove the \ at the end of the folder: "E:\Music", not "E:\Music\"`)
	}
	return folder, nil
}
