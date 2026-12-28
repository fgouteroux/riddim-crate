package skills

import "strings"

// firstPlace is the first folder where the skill looks for the program.
const (
	firstPlace = `"$env:USERPROFILE\Documents\riddim-crate"`
	between    = ", "
)

func ownSkill(text string) string { return text }

// quoted writes a folder for PowerShell.
func quoted(folder string) string { return "'" + strings.ReplaceAll(folder, "'", "''") + "'" }
