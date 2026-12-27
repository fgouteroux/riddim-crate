// Package serato reads and writes the crates of Serato, and backs up its
// library. It knows nothing about the tracks themselves.
package serato

import (
	"encoding/binary"
	"errors"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/unicode/norm"
)

// A .crate file is a sequence of chunks: a 4-letter tag, a 4-byte big-endian
// size, then the data. Text is big-endian UTF-16.

const crateVersion = "1.0/Serato ScratchLive Crate"

var errCrate = errors.New("unreadable crate file")

func AppendChunk(dst []byte, tag string, data []byte) []byte {
	dst = append(dst, tag...)
	dst = binary.BigEndian.AppendUint32(dst, uint32(len(data)))
	return append(dst, data...)
}

func encodeText(s string) []byte {
	var out []byte
	for _, u := range utf16.Encode([]rune(s)) {
		out = binary.BigEndian.AppendUint16(out, u)
	}
	return out
}

func decodeText(b []byte) string {
	units := make([]uint16, len(b)/2)
	for i := range units {
		units[i] = binary.BigEndian.Uint16(b[2*i:])
	}
	return string(utf16.Decode(units))
}

func NewCrate() []byte {
	return AppendChunk(nil, "vrsn", encodeText(crateVersion))
}

// AppendTracks adds tracks to the end of a crate.
func AppendTracks(crate []byte, paths []string) []byte {
	for _, p := range paths {
		crate = AppendChunk(crate, "otrk", AppendChunk(nil, "ptrk", encodeText(p)))
	}
	return crate
}

// eachChunk calls fn for each chunk and fails if the sizes are inconsistent.
func eachChunk(b []byte, fn func(tag string, data []byte) error) error {
	for len(b) > 0 {
		if len(b) < 8 {
			return errCrate
		}
		size := uint64(binary.BigEndian.Uint32(b[4:8]))
		if size > uint64(len(b)-8) {
			return errCrate
		}
		if err := fn(string(b[:4]), b[8:8+size]); err != nil {
			return err
		}
		b = b[8+size:]
	}
	return nil
}

// CratePaths returns the track paths of a crate.
func CratePaths(b []byte) ([]string, error) {
	if len(b) < 8 || string(b[:4]) != "vrsn" {
		return nil, errCrate
	}
	var paths []string
	err := eachChunk(b, func(tag string, data []byte) error {
		if tag != "otrk" {
			return nil
		}
		return eachChunk(data, func(tag string, data []byte) error {
			if tag == "ptrk" {
				paths = append(paths, decodeText(data))
			}
			return nil
		})
	})
	return paths, err
}

// removeTracks returns a crate without some tracks, given by comparison key,
// and how many were removed. The rest is kept as is.
func removeTracks(crate []byte, gone map[string]bool) ([]byte, int, error) {
	if _, err := CratePaths(crate); err != nil {
		return nil, 0, err
	}
	var out []byte
	n := 0
	err := eachChunk(crate, func(tag string, data []byte) error {
		if tag == "otrk" {
			remove := false
			if err := eachChunk(data, func(tag string, data []byte) error {
				remove = remove || tag == "ptrk" && gone[PathKey(decodeText(data))]
				return nil
			}); err != nil {
				return err
			}
			if remove {
				n++
				return nil
			}
		}
		out = AppendChunk(out, tag, data)
		return nil
	})
	return out, n, err
}

// ReplaceTracks returns a crate where some tracks, given by comparison key, are
// replaced by others, and how many were. A track is not added twice. The rest is
// kept as is.
func ReplaceTracks(crate []byte, instead map[string]string) ([]byte, int, error) {
	paths, err := CratePaths(crate)
	if err != nil {
		return nil, 0, err
	}
	have := map[string]bool{}
	for _, p := range paths {
		have[PathKey(p)] = true
	}
	var out []byte
	n := 0
	err = eachChunk(crate, func(tag string, data []byte) error {
		if tag != "otrk" {
			out = AppendChunk(out, tag, data)
			return nil
		}
		var entry []byte
		double := false
		if err := eachChunk(data, func(tag string, data []byte) error {
			if tag == "ptrk" {
				if to, ok := instead[PathKey(decodeText(data))]; ok {
					n++
					double = have[PathKey(to)]
					have[PathKey(to)] = true
					data = encodeText(to)
				}
			}
			entry = AppendChunk(entry, tag, data)
			return nil
		}); err != nil {
			return err
		}
		if !double {
			out = AppendChunk(out, "otrk", entry)
		}
		return nil
	})
	return out, n, err
}

// PathKey is used to compare two paths: Windows ignores case, and the same
// accent can be encoded in two ways.
func PathKey(p string) string {
	return strings.ToLower(norm.NFC.String(p))
}

// missing returns the paths in want that are not in have.
func missing(want, have []string) []string {
	known := make(map[string]bool, len(have))
	for _, p := range have {
		known[PathKey(p)] = true
	}
	var out []string
	for _, p := range want {
		if !known[PathKey(p)] {
			out = append(out, p)
		}
	}
	return out
}
