// Resources makes rsrc_windows_amd64.syso, which "go build" adds to the program:
// its icon, what Windows shows in its properties, and how it starts. Run it from
// the main folder, after a change of the icon or of the version:
//
//	go run ./tools/resources
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"unicode/utf16"

	"riddim-crate/internal/about"
)

func main() {
	icon, err := os.ReadFile("icon.ico")
	if err == nil {
		var data []byte
		if data, err = build(icon); err == nil {
			err = os.WriteFile("rsrc_windows_amd64.syso", data, 0o644)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// Kinds of resources, as Windows numbers them.
const (
	kindIcon      = 3
	kindIconGroup = 14
	kindVersion   = 16
	kindManifest  = 24
	english       = 0x409
)

// manifest asks for no console when the program is started from Explorer: it
// would show for a moment before the window. In a terminal, it still writes
// there. Only Windows 11 24H2 and later read this.
const manifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <application>
    <windowsSettings>
      <consoleAllocationPolicy xmlns="http://schemas.microsoft.com/SMI/2024/WindowsSettings">detached</consoleAllocationPolicy>
    </windowsSettings>
  </application>
</assembly>
`

type resource struct {
	kind, id uint32
	data     []byte
}

func build(icon []byte) ([]byte, error) {
	list, err := icons(icon)
	if err != nil {
		return nil, err
	}
	version, err := versionInfo()
	if err != nil {
		return nil, err
	}
	return object(append(list, resource{kindVersion, 1, version}, resource{kindManifest, 1, []byte(manifest)})), nil
}

// icons separates the pictures of an .ico file, and lists them in a group.
func icons(ico []byte) ([]resource, error) {
	const header, entry = 6, 16
	bad := errors.New("icon.ico cannot be read")
	if len(ico) < header || binary.LittleEndian.Uint16(ico[2:]) != 1 {
		return nil, bad
	}
	count := int(binary.LittleEndian.Uint16(ico[4:]))
	if count == 0 || len(ico) < header+count*entry {
		return nil, bad
	}
	var list []resource
	group := bytes.Clone(ico[:header])
	for i := range count {
		e := ico[header+i*entry:][:entry]
		size, at := uint64(binary.LittleEndian.Uint32(e[8:])), uint64(binary.LittleEndian.Uint32(e[12:]))
		if at+size > uint64(len(ico)) {
			return nil, bad
		}
		list = append(list, resource{kindIcon, uint32(i + 1), ico[at : at+size]})
		group = append(group, e[:12]...)
		group = binary.LittleEndian.AppendUint16(group, uint16(i+1))
	}
	return append(list, resource{kindIconGroup, 1, group}), nil
}

// versionInfo is what the Details tab of the properties shows.
func versionInfo() ([]byte, error) {
	var v [3]uint16
	if n, err := fmt.Sscanf(about.Version, "%d.%d.%d", &v[0], &v[1], &v[2]); n != 3 || err != nil {
		return nil, fmt.Errorf("the version %q is not made of three numbers", about.Version)
	}
	high, low := uint32(v[0])<<16|uint32(v[1]), uint32(v[2])<<16
	var fixed []byte
	for _, n := range []uint32{0xFEEF04BD, 0x10000, high, low, high, low, 0x3F, 0, 0x40004, 1, 0, 0, 0} { // a Windows program
		fixed = binary.LittleEndian.AppendUint32(fixed, n)
	}
	var texts [][]byte
	for _, t := range [][2]string{
		{"CompanyName", about.Author},
		{"FileDescription", "RiddimCrate"},
		{"FileVersion", about.Version},
		{"InternalName", "RiddimCrate"},
		{"LegalCopyright", "© 2026 " + about.Author + ", " + about.License + " - " + about.Code},
		{"OriginalFilename", "RiddimCrate.exe"},
		{"ProductName", "RiddimCrate"},
		{"ProductVersion", about.Version},
		{"Comments", about.Site},
	} {
		texts = append(texts, block(t[0], true, wide(t[1])))
	}
	return block("VS_VERSION_INFO", false, fixed,
		block("StringFileInfo", true, nil, block("040904B0", true, nil, texts...)),
		block("VarFileInfo", true, nil, block("Translation", false, []byte{0x09, 0x04, 0xB0, 0x04}))), nil
}

// block is a part of the version, which can contain others.
func block(key string, text bool, value []byte, children ...[]byte) []byte {
	b := make([]byte, 6)
	size := len(value)
	if text {
		size /= 2 // counted in characters
		b[4] = 1
	}
	binary.LittleEndian.PutUint16(b[2:], uint16(size))
	b = append(pad(append(b, wide(key)...), 4), value...)
	for _, c := range children {
		b = append(pad(b, 4), c...)
	}
	binary.LittleEndian.PutUint16(b, uint16(len(b)))
	return b
}

func wide(s string) []byte {
	var b []byte
	for _, c := range append(utf16.Encode([]rune(s)), 0) {
		b = binary.LittleEndian.AppendUint16(b, c)
	}
	return b
}

func pad(b []byte, to int) []byte {
	for len(b)%to != 0 {
		b = append(b, 0)
	}
	return b
}

// object puts the resources, sorted by kind then number, in a COFF object file
// with one section: a tree of folders (kind, number, language), the place of
// each resource, then their content.
func object(list []resource) []byte {
	const folder, entry, place = 16, 8, 16
	le := binary.LittleEndian
	kinds := 0
	for i, r := range list {
		if i == 0 || r.kind != list[i-1].kind {
			kinds++
		}
	}
	numbersAt := folder + kinds*entry
	languagesAt := numbersAt + kinds*folder + len(list)*entry
	placesAt := languagesAt + len(list)*(folder+entry)
	contentAt := placesAt + len(list)*place

	head := func(b []byte, entries int) []byte {
		b = append(b, make([]byte, 14)...)
		return le.AppendUint16(b, uint16(entries))
	}
	const isFolder = 1 << 31
	root, numbers := head(nil, kinds), []byte(nil)
	var languages, places, content []byte
	var moved []int // what depends on the place of the section in the program
	for i := 0; i < len(list); {
		n := 1
		for i+n < len(list) && list[i+n].kind == list[i].kind {
			n++
		}
		root = le.AppendUint32(le.AppendUint32(root, list[i].kind), uint32(numbersAt+len(numbers))|isFolder)
		numbers = head(numbers, n)
		for _, r := range list[i : i+n] {
			numbers = le.AppendUint32(le.AppendUint32(numbers, r.id), uint32(languagesAt+len(languages))|isFolder)
			languages = head(languages, 1)
			languages = le.AppendUint32(le.AppendUint32(languages, english), uint32(placesAt+len(places)))
			moved = append(moved, placesAt+len(places))
			places = le.AppendUint32(le.AppendUint32(places, uint32(contentAt+len(content))), uint32(len(r.data)))
			places = append(places, make([]byte, 8)...)
			content = pad(append(content, r.data...), 8)
		}
		i += n
	}
	section := bytes.Join([][]byte{root, numbers, languages, places, content}, nil)

	const fileHeader, sectionHeader, relocation = 20, 40, 10
	sectionAt := fileHeader + sectionHeader
	relocationsAt := sectionAt + len(section)
	symbolsAt := relocationsAt + len(moved)*relocation

	b := le.AppendUint16(nil, 0x8664) // amd64
	b = le.AppendUint16(b, 1)         // sections
	b = le.AppendUint32(b, 0)         // no date, so that the file is always the same
	b = le.AppendUint32(b, uint32(symbolsAt))
	b = le.AppendUint32(b, 1) // symbols
	b = le.AppendUint32(b, 0)

	b = append(b, ".rsrc\x00\x00\x00"...)
	for _, n := range []int{0, 0, len(section), sectionAt, relocationsAt, 0} {
		b = le.AppendUint32(b, uint32(n))
	}
	b = le.AppendUint32(b, uint32(len(moved)))
	b = le.AppendUint32(b, 0x40000040) // data, read only

	b = append(b, section...)
	for _, at := range moved {
		b = le.AppendUint32(b, uint32(at))
		b = le.AppendUint32(b, 0) // the symbol below
		b = le.AppendUint16(b, 3) // address without the base of the program
	}
	b = append(b, ".rsrc\x00\x00\x00"...)
	b = le.AppendUint32(b, 0)
	b = le.AppendUint16(b, 1) // section
	b = le.AppendUint16(b, 0)
	b = append(b, 3, 0)          // static
	return le.AppendUint32(b, 4) // no long names
}
