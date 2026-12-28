package skills

import (
	"regexp"
	"strings"
)

// firstPlace is the first folder where the skill looks for the program.
const (
	firstPlace = `"$HOME/Documents/riddim-crate"`
	between    = " "
)

const findProgram = "find " + firstPlace + ` "$HOME/Documents" "$HOME/Downloads" "$HOME/Desktop" /Applications /Applications/RiddimCrate.app/Contents/MacOS "$HOME/Applications/RiddimCrate.app/Contents/MacOS" "$HOME/Downloads/RiddimCrate.app/Contents/MacOS" -maxdepth 1 -type f -name 'RiddimCrate*' -perm +111 -exec ls -t {} + 2>/dev/null | while IFS= read -r f; do "$f" -h 2>/dev/null | grep -q -e -save-set && echo "$f" && break; done`

var findOnWindows = regexp.MustCompile(`(?m)^"\$env:USERPROFILE.*$`)

// ownSkill turns the skill, which is written for Windows, into one for a Mac.
func ownSkill(text string) string {
	text = findOnWindows.ReplaceAllLiteralString(text, findProgram)
	return strings.NewReplacer(
		"```powershell", "```bash",
		`& "<exe>"`, `"<exe>"`,
		"RiddimCrate.exe", "RiddimCrate",
		"RiddimCrate on Windows", "RiddimCrate on a Mac",
		"the Windows computer of the user", "the Mac of the user",
	).Replace(text)
}

// quoted writes a folder for the shell. Until the user moves the application,
// macOS runs it from a folder that will not exist any more the next time.
func quoted(folder string) string {
	if strings.Contains(folder, "/AppTranslocation/") {
		folder = "/Applications/RiddimCrate.app/Contents/MacOS"
	}
	return "'" + strings.ReplaceAll(folder, "'", `'\''`) + "'"
}
