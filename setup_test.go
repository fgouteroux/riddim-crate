package main

import (
	"os"
	"testing"
)

// The tests never see the preferences and the log of the user.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "riddimcrate-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("AppData", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
