package disk

import (
	"bytes"
	"encoding/binary"
)

// systemMark is what macOS writes by itself on the files that a program makes.
const systemMark = "com.apple.provenance"

// onlyMark tells whether a "._" file holds nothing but systemMark: no tag, no
// comment, no icon. Its format is AppleDouble, with the attributes after the
// information of the Finder. Anything unexpected gives false.
func onlyMark(b []byte) bool {
	const header, entry = 26, 12
	be := binary.BigEndian
	if len(b) < header || be.Uint32(b) != 0x00051607 || be.Uint32(b[4:]) != 0x00020000 {
		return false
	}
	marked := false
	for i := range int(be.Uint16(b[24:])) {
		at := header + i*entry
		if len(b) < at+entry {
			return false
		}
		id, start, size := be.Uint32(b[at:]), uint64(be.Uint32(b[at+4:])), uint64(be.Uint32(b[at+8:]))
		if start+size > uint64(len(b)) {
			return false
		}
		data := b[start : start+size]
		switch id {
		case 9: // information of the Finder, then the attributes
			if len(data) < 32 || len(bytes.Trim(data[:32], "\x00")) > 0 || !markAlone(b, int(start)+34) {
				return false
			}
			marked = true
		case 2: // resources: macOS writes an empty list
			if len(data) > 0 && (len(data) != 286 || be.Uint32(data[8:]) != 0 || be.Uint32(data[12:]) != 30) {
				return false
			}
		default:
			return false
		}
	}
	return marked
}

// markAlone reads the list of attributes that starts at at.
func markAlone(b []byte, at int) bool {
	const header, entry = 36, 11
	if len(b) < at+header+entry || string(b[at:at+4]) != "ATTR" || binary.BigEndian.Uint16(b[at+34:]) != 1 {
		return false
	}
	name := b[at+header+entry:]
	size := int(b[at+header+entry-1]) // with a zero at the end
	return size <= len(name) && string(name[:size]) == systemMark+"\x00"
}
