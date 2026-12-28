// Macapp makes RiddimCrate.app, for Macs with an Intel or an Apple chip, and
// RiddimCrate-mac.zip, which holds it. Run it on a Mac, from the main folder:
//
//	go run ./tools/macapp
//
// It needs the command line tools of Xcode. The application is not signed with
// an account of Apple: macOS asks to allow it the first time.
package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"

	"riddim-crate/internal/about"
)

const (
	app     = "RiddimCrate.app"
	archive = "RiddimCrate-mac.zip"
	// oldest is the first macOS that Go supports. It is also in
	// internal/win/native_darwin.go.
	oldest = "13.0"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
	fmt.Println(app, "and", archive, "are ready.")
}

func run() error {
	icon, err := os.ReadFile("icon.ico")
	if err != nil {
		return err
	}
	files, err := contents(icon)
	if err != nil {
		return err
	}
	tmp, err := os.MkdirTemp("", "macapp")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	var programs []string
	for _, chip := range []string{"amd64", "arm64"} {
		p := filepath.Join(tmp, chip)
		cmd := exec.Command("go", "build", "-trimpath", "-o", p, ".")
		cmd.Env = append(os.Environ(), "GOOS=darwin", "GOARCH="+chip, "CGO_ENABLED=1")
		if err := do(cmd); err != nil {
			return err
		}
		programs = append(programs, p)
	}

	// only what this tool makes is ever replaced
	if err := os.RemoveAll(app); err != nil {
		return err
	}
	for name, data := range files {
		file := filepath.Join(app, "Contents", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(file, data, 0o644); err != nil {
			return err
		}
	}
	program := filepath.Join(app, "Contents", "MacOS", "RiddimCrate")
	if err := os.MkdirAll(filepath.Dir(program), 0o755); err != nil {
		return err
	}
	if err := do(exec.Command("lipo", append([]string{"-create", "-output", program}, programs...)...)); err != nil {
		return err
	}
	// "-": without an account. A Mac with an Apple chip refuses a program
	// without any signature.
	if err := do(exec.Command("codesign", "--force", "--sign", "-", app)); err != nil {
		return err
	}
	if err := do(exec.Command("codesign", "--verify", "--deep", "--strict", app)); err != nil {
		return err
	}
	return pack(app, archive)
}

func do(cmd *exec.Cmd) error {
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w\n%s", strings.Join(cmd.Args, " "), err, out)
	}
	return nil
}

// contents gives the files of the application, except the program.
func contents(ico []byte) (map[string][]byte, error) {
	icon, err := icns(ico)
	if err != nil {
		return nil, err
	}
	license, err := os.ReadFile("LICENSE")
	if err != nil {
		return nil, err
	}
	var plist bytes.Buffer
	err = infoPlist.Execute(&plist, map[string]any{"Version": about.Version, "Author": about.Author, "License": about.License, "Oldest": oldest, "Uses": uses})
	if err != nil {
		return nil, err
	}
	var english, french strings.Builder
	for _, u := range uses {
		fmt.Fprintf(&english, "%s = %q;\n", u.Key, u.English)
		fmt.Fprintf(&french, "%s = %q;\n", u.Key, u.French)
	}
	return map[string][]byte{
		"Info.plist":                           plist.Bytes(),
		"Resources/RiddimCrate.icns":           icon,
		"Resources/LICENSE":                    license,
		"Resources/en.lproj/InfoPlist.strings": []byte(english.String()),
		"Resources/fr.lproj/InfoPlist.strings": []byte(french.String()),
	}, nil
}

// uses are what macOS shows when it asks the user to allow a folder.
var uses = []struct{ Key, English, French string }{
	{"NSRemovableVolumesUsageDescription", "RiddimCrate reads the music and the Serato library of this disk.", "RiddimCrate lit la musique et la bibliothèque Serato de ce disque."},
	{"NSNetworkVolumesUsageDescription", "RiddimCrate reads the music of this disk.", "RiddimCrate lit la musique de ce disque."},
	{"NSDesktopFolderUsageDescription", "RiddimCrate reads the music that is on your desktop.", "RiddimCrate lit la musique qui est sur votre bureau."},
	{"NSDocumentsFolderUsageDescription", "RiddimCrate reads the music that is in your documents.", "RiddimCrate lit la musique qui est dans vos documents."},
	{"NSDownloadsFolderUsageDescription", "RiddimCrate reads the music that is in your downloads.", "RiddimCrate lit la musique qui est dans vos téléchargements."},
}

// The page comes from the program itself, at 127.0.0.1: NSAllowsLocalNetworking
// lets the window show it.
var infoPlist = template.Must(template.New("").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>RiddimCrate</string>
	<key>CFBundleIdentifier</key><string>io.github.fgouteroux.riddim-crate</string>
	<key>CFBundleExecutable</key><string>RiddimCrate</string>
	<key>CFBundleIconFile</key><string>RiddimCrate</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
	<key>CFBundleShortVersionString</key><string>{{.Version}}</string>
	<key>CFBundleVersion</key><string>{{.Version}}</string>
	<key>CFBundleDevelopmentRegion</key><string>en</string>
	<key>CFBundleLocalizations</key><array><string>en</string><string>fr</string></array>
	<key>LSMinimumSystemVersion</key><string>{{.Oldest}}</string>
	<key>LSApplicationCategoryType</key><string>public.app-category.music</string>
	<key>NSHumanReadableCopyright</key><string>{{.Author}}, {{.License}}</string>
	<key>NSHighResolutionCapable</key><true/>
	<key>NSPrincipalClass</key><string>NSApplication</string>
	<key>NSAppTransportSecurity</key><dict><key>NSAllowsLocalNetworking</key><true/></dict>
	<key>CFBundleDocumentTypes</key>
	<array><dict>
		<key>CFBundleTypeName</key><string>Folder</string>
		<key>CFBundleTypeRole</key><string>Viewer</string>
		<key>LSHandlerRank</key><string>None</string>
		<key>LSItemContentTypes</key><array><string>public.folder</string><string>public.volume</string></array>
	</dict></array>
{{- range .Uses}}
	<key>{{.Key}}</key><string>{{.English}}</string>
{{- end}}
</dict>
</plist>
`))

// icns makes the icon of a Mac from the PNG pictures of an .ico file. A picture
// is used for its size, and for half of it on a Retina screen.
func icns(ico []byte) ([]byte, error) {
	const header, entry = 6, 16
	bad := errors.New("icon.ico cannot be read")
	if len(ico) < header || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil, bad
	}
	count := int(binary.LittleEndian.Uint16(ico[4:]))
	if len(ico) < header+count*entry {
		return nil, bad
	}
	pictures := map[int][]byte{}
	for i := range count {
		e := ico[header+i*entry:][:entry]
		size, at := uint64(binary.LittleEndian.Uint32(e[8:])), uint64(binary.LittleEndian.Uint32(e[12:]))
		if at+size > uint64(len(ico)) || !bytes.HasPrefix(ico[at:at+size], []byte("\x89PNG")) {
			return nil, bad
		}
		width := int(e[0])
		if width == 0 {
			width = 256
		}
		pictures[width] = ico[at : at+size]
	}
	var body []byte
	for _, k := range []struct {
		kind  string
		width int
	}{{"icp4", 16}, {"icp5", 32}, {"ic07", 128}, {"ic08", 256}, {"ic11", 32}, {"ic12", 64}, {"ic13", 256}} {
		p := pictures[k.width]
		if p == nil {
			return nil, fmt.Errorf("icon.ico has no picture of %d pixels", k.width)
		}
		body = append(body, k.kind...)
		body = binary.BigEndian.AppendUint32(body, uint32(8+len(p)))
		body = append(body, p...)
	}
	return append(binary.BigEndian.AppendUint32([]byte("icns"), uint32(8+len(body))), body...), nil
}

// pack writes the folder in a zip, without what macOS adds to files and without
// dates, so that the zip only depends on what is in it.
func pack(folder, file string) error {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	err := filepath.WalkDir(folder, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("%s is not a file", path)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		h := &zip.FileHeader{Name: filepath.ToSlash(path), Method: zip.Deflate}
		h.SetMode(0o644)
		if filepath.Base(filepath.Dir(path)) == "MacOS" {
			h.SetMode(0o755)
		}
		w, err := z.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = w.Write(data)
		return err
	})
	if err == nil {
		err = z.Close()
	}
	if err != nil {
		return err
	}
	return os.WriteFile(file, b.Bytes(), 0o644)
}
