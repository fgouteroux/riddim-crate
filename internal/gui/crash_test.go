package gui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestKeepCrash(t *testing.T) {
	settings := filepath.Join(os.Getenv("RIDDIMCRATE_CRASH_TEST"), "settings.json")
	if filepath.Dir(settings) != "." { // the program started below
		defer keepCrash(settings)()
		done := make(chan struct{})
		go func() { panic("stopped by itself") }()
		<-done
	}

	dir := t.TempDir()
	name := filepath.Join(dir, crashName)
	cmd := exec.Command(os.Args[0], "-test.run=^TestKeepCrash$")
	cmd.Env = append(os.Environ(), "RIDDIMCRATE_CRASH_TEST="+dir)
	if cmd.Run() == nil {
		t.Error("it did not stop")
	}
	if data, err := os.ReadFile(name); err != nil || !strings.Contains(string(data), "stopped by itself") {
		t.Errorf("%q, %v", data, err)
	}

	os.Remove(name)
	keepCrash(filepath.Join(dir, "settings.json"))()
	if _, err := os.Stat(name); err == nil {
		t.Error("an empty file is left")
	}
}
