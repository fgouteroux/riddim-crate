package main

import "testing"

func TestCleanFolder(t *testing.T) {
	if got, err := cleanFolder(`E:\My Music"`); got != `E:\My Music` || err != nil {
		t.Errorf("%q, %v", got, err)
	}
	if _, err := cleanFolder(`E:\My Music" -open`); err == nil {
		t.Error("a quote inside a folder was accepted")
	}
}
