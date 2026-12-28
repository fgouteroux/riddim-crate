package serato

import (
	"os"
	"testing"
)

// lock keeps a file from being renamed, as a program that uses it does.
func lock(t *testing.T, file string) (unlock func()) {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	return func() { f.Close() }
}
