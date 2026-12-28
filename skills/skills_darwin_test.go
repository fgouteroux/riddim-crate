package skills

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestSet(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "DJ's tools")
	got := Set(folder)
	if !strings.HasPrefix(got, "---\nname: "+SetName+"\n") {
		t.Errorf("the skill starts with %q", got[:40])
	}
	if left := regexp.MustCompile(`(?i).*(powershell|windows|\.exe|\$env|& ").*`).FindAllString(got, -1); left != nil {
		t.Errorf("%q", left)
	}

	if s := Set("/private/var/folders/x/AppTranslocation/1/d/RiddimCrate.app/Contents/MacOS"); strings.Contains(s, "Translocation") {
		t.Error("a folder that will not stay is in the skill")
	}

	// the command must find the program, in any shell
	program := filepath.Join(folder, "RiddimCrate")
	os.Mkdir(folder, 0o755)
	os.WriteFile(filepath.Join(folder, "RiddimCrate-old"), []byte("#!/bin/sh\necho -update\n"), 0o755)
	os.WriteFile(filepath.Join(folder, "RiddimCrate.txt"), []byte("-save-set"), 0o644)
	os.WriteFile(program, []byte("#!/bin/sh\necho '  -save-set'\n"), 0o755)
	find := regexp.MustCompile(`(?m)^find .*$`).FindString(got)
	find = strings.Replace(find, "/Applications /Applications/RiddimCrate.app/Contents/MacOS ", "", 1) // only what this test made
	for _, shell := range []string{"/bin/zsh", "/bin/bash"} {
		cmd := exec.Command(shell, "-c", find)
		cmd.Env = []string{"HOME=" + t.TempDir(), "PATH=/usr/bin:/bin"}
		if out, err := cmd.Output(); err != nil || string(out) != program+"\n" {
			t.Errorf("%s: %q, %v", shell, out, err)
		}
	}
}
