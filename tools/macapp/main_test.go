package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"riddim-crate/internal/about"
)

func TestContents(t *testing.T) {
	t.Chdir("../..")
	ico, err := os.ReadFile("icon.ico")
	if err != nil {
		t.Fatal(err)
	}
	files, err := contents(ico)
	if err != nil {
		t.Fatal(err)
	}
	plist := string(files["Info.plist"])
	if !strings.Contains(plist, "<key>CFBundleShortVersionString</key><string>"+about.Version+"</string>") {
		t.Error("not the version of the program")
	}
	for d := xml.NewDecoder(strings.NewReader(plist)); ; {
		if _, err := d.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatal(err)
		}
	}
	native, err := os.ReadFile("internal/win/native_darwin.go")
	if err != nil || strings.Count(string(native), "-mmacosx-version-min="+oldest+"\n") != 2 {
		t.Error("the window is not built for the same macOS", err)
	}
	for _, u := range uses {
		if !strings.Contains(string(files["Resources/fr.lproj/InfoPlist.strings"]), u.Key+` = "`+u.French+"\";\n") {
			t.Errorf("no French text for %s", u.Key)
		}
	}
}

func TestIcns(t *testing.T) {
	ico, err := os.ReadFile("../../icon.ico")
	if err != nil {
		t.Fatal(err)
	}
	got, err := icns(ico)
	if err != nil {
		t.Fatal(err)
	}
	if string(got[:4]) != "icns" || int(binary.BigEndian.Uint32(got[4:])) != len(got) {
		t.Fatalf("header %q", got[:8])
	}
	widths := map[string]int{"icp4": 16, "icp5": 32, "ic07": 128, "ic08": 256, "ic11": 32, "ic12": 64, "ic13": 256}
	for rest := got[8:]; len(rest) > 0; {
		n := binary.BigEndian.Uint32(rest[4:])
		p, err := png.DecodeConfig(bytes.NewReader(rest[8:n]))
		if kind := string(rest[:4]); err != nil || p.Width != widths[kind] || p.Height != p.Width {
			t.Errorf("%s: %d x %d, %v", kind, p.Width, p.Height, err)
		}
		rest = rest[n:]
	}
	for _, bad := range []string{"", "\x00\x00\x01\x00\x01\x00", "\x00\x00\x01\x00\x01\x00________\xff\xff\xff\xff\xff\xff\xff\xff"} {
		if _, err := icns([]byte(bad)); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPack(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, f := range []string{"A.app/Contents/Info.plist", "A.app/Contents/MacOS/A"} {
		os.MkdirAll(filepath.Dir(f), 0o755)
		os.WriteFile(f, []byte(f), 0o644)
	}
	if err := pack("A.app", "a.zip"); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader("a.zip")
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	var got []string
	for _, f := range z.File {
		got = append(got, f.Mode().String()+" "+f.Name)
	}
	if s := strings.Join(got, ", "); s != "-rw-r--r-- A.app/Contents/Info.plist, -rwxr-xr-x A.app/Contents/MacOS/A" {
		t.Error(s)
	}
}
