package gui

import (
	"os"
	"testing"

	"riddim-crate/internal/fixture"
)

// The tests never see the preferences and the log of the user.
func TestMain(m *testing.M) {
	fixture.RealTemp()
	dir, err := os.MkdirTemp("", "riddimcrate-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("AppData", dir)
	os.Setenv("HOME", dir) // the same on a Mac
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
