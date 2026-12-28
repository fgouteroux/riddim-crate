package disk

import (
	"encoding/binary"
	"strings"
	"testing"
)

// double makes a "._" file as macOS does.
func double(finder string, attributes ...string) []byte {
	be := binary.BigEndian
	b := make([]byte, 4096)
	copy(b, "\x00\x05\x16\x07\x00\x02\x00\x00Mac OS X        \x00\x02")
	for i, v := range []uint32{9, 50, 3760, 2, 3810, 286} {
		be.PutUint32(b[26+4*i:], v)
	}
	copy(b[50:], finder)
	copy(b[84:], "ATTR")
	be.PutUint16(b[118:], uint16(len(attributes)))
	at := 120
	for _, a := range attributes {
		b[at+10] = byte(len(a) + 1)
		copy(b[at+11:], a)
		at += (11 + len(a) + 1 + 3) &^ 3
	}
	be.PutUint32(b[3810:], 256)
	be.PutUint32(b[3814:], 256)
	be.PutUint32(b[3822:], 30)
	return b
}

func TestOnlyMark(t *testing.T) {
	alone := double("", systemMark)
	if !onlyMark(alone) {
		t.Error("the mark of macOS alone is not recognized")
	}
	icon := double("", systemMark)
	binary.BigEndian.PutUint32(icon[3818:], 12)
	for name, b := range map[string][]byte{
		"a tag":           double("", "com.apple.metadata:_kMDItemUserTags"),
		"a tag too":       double("", systemMark, "com.apple.metadata:_kMDItemUserTags"),
		"a longer name":   double("", systemMark+"2"),
		"no attribute":    double(""),
		"a Finder color":  double("\x00\x00\x00\x00\x00\x00\x00\x00\x00\x0c", systemMark),
		"resources":       icon,
		"a cut file":      alone[:200],
		"an empty file":   nil,
		"something else":  []byte(strings.Repeat("music", 100)),
		"only its start":  alone[:26],
		"a cut attribute": alone[:125],
	} {
		if onlyMark(b) {
			t.Errorf("%s would be removed", name)
		}
	}
}
