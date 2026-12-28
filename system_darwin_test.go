package main

import (
	"regexp"
	"testing"
)

func TestHelpOfMac(t *testing.T) {
	if left := regexp.MustCompile(`(?i).*(windows|\.exe|recycle|appdata|\w:\\|\.\\).*`).FindAllString(ownHelp(helpText), -1); left != nil {
		t.Errorf("%q", left)
	}
	if o, err := parseArgs([]string{`/Volumes/A/7" singles`}); err != nil || o.Source != `/Volumes/A/7" singles` {
		t.Errorf("%+v, %v", o, err)
	}
}
