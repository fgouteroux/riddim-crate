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

// Set gives the content of SKILL.md for a program that is in this folder, so that
// the AI finds it wherever it is.
func Set(folder string) string {
	return strings.Replace(ownSkill(set), firstPlace, quoted(folder)+between+firstPlace, 1)
}
