// Package skills holds the files that explain to an AI how to use the program.
package skills

import (
	_ "embed"
	"strings"
)

// SetName is the name of the skill that builds a set, and of its folder.
const SetName = "riddimcrate-set"

//go:embed riddimcrate-set/SKILL.md
var set string

// firstPlace is the first folder where the skill looks for the program.
const firstPlace = `"$env:USERPROFILE\Documents\riddim-crate"`

// Set gives the content of SKILL.md for a program that is in this folder, so that
// the AI finds it wherever it is.
func Set(folder string) string {
	quoted := "'" + strings.ReplaceAll(folder, "'", "''") + "'" // for PowerShell
	return strings.Replace(set, firstPlace, quoted+", "+firstPlace, 1)
}
