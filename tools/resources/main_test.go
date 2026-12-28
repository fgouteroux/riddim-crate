package main

import (
	"bytes"
	"os"
	"testing"

	"riddim-crate/internal/about"
)

// The properties of the program must say the same version as its window.
func TestResourcesUpToDate(t *testing.T) {
	icon, err := os.ReadFile("../../icon.ico")
	if err != nil {
		t.Fatal(err)
	}
	want, err := build(icon)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile("../../rsrc_windows_amd64.syso")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Error("rsrc_windows_amd64.syso is out of date: go run ./tools/resources")
	}
	if !bytes.Contains(got, wide(about.Version)) || !bytes.Contains(got, wide(about.Site)) {
		t.Error("no version or address")
	}
}

func TestBadIcon(t *testing.T) {
	for _, data := range []string{"", "\x00\x00\x01\x00\x01\x00", "\x00\x00\x01\x00\x01\x00________\xff\xff\xff\xff\xff\xff\xff\xff"} {
		if _, err := build([]byte(data)); err == nil {
			t.Errorf("%q accepted", data)
		}
	}
}
