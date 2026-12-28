package music

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
)

const wrapped = "MP3 inside a WAV file: it may play, or not"

// Repairable reports whether Unwrap can make a normal MP3 of the track.
func (t *Track) Repairable() bool { return t.Checked && t.Sound.text == wrapped }

// Unwrap takes an MP3 out of the WAV that surrounds it. The sound and the tags
// are copied as they are, to a new file in the same folder. The original is
// left alone.
func Unwrap(file string) (repaired string, err error) {
	f, err := os.Open(file)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	parts, err := unwrapParts(f, info.Size())
	if err != nil {
		return "", err
	}

	out, err := os.CreateTemp(filepath.Dir(file), "riddimcrate-*.new")
	if err != nil {
		return "", err
	}
	defer func() {
		out.Close()
		if err != nil {
			os.Remove(out.Name())
			repaired = ""
		}
	}()
	written, size := sha256.New(), int64(0)
	for _, p := range parts {
		n, err := io.Copy(io.MultiWriter(out, written), io.NewSectionReader(f, p.start, p.size))
		if err != nil {
			return "", err
		}
		if n != p.size {
			return "", io.ErrUnexpectedEOF
		}
		size += n
	}
	if err := out.Sync(); err != nil {
		return "", err
	}
	// what is on the drive must be what was read, and be a good MP3
	saved := sha256.New()
	if _, err := io.Copy(saved, io.NewSectionReader(out, 0, size)); err != nil {
		return "", err
	}
	if !bytes.Equal(saved.Sum(nil), written.Sum(nil)) {
		return "", errors.New("the repaired file could not be written correctly")
	}
	if pr, err := checkReader(out, size, ".mp3"); err != nil {
		return "", err
	} else if pr.Kind != "" {
		return "", errors.New("the sound inside is damaged too")
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return out.Name(), os.Chtimes(out.Name(), info.ModTime(), info.ModTime())
}

// unwrapParts returns the parts of the file to keep, in order: the tags at the
// beginning, the sound, and the old tags at the end.
func unwrapParts(r io.ReaderAt, size int64) ([]audio, error) {
	a := findAudio(r, size)
	end := a.start + a.size
	head := make([]byte, 12)
	if _, err := r.ReadAt(head, a.start); err != nil || fileType(head) != "WAV" {
		return nil, errors.New("the sound was not found in this file")
	}
	first := audio{size: a.start}
	var sound audio
	mp3 := false
	for at := a.start + 12; at+8 <= end; {
		if _, err := r.ReadAt(head, at); err != nil && err != io.EOF {
			return nil, err
		}
		body, n := at+8, int64(binary.LittleEndian.Uint32(head[4:]))
		n = min(n, end-body) // some programs write a wrong size
		switch string(head[:4]) {
		case "fmt ":
			mp3 = n >= 2 && head[8] == 0x55 && head[9] == 0
		case "data":
			if sound.size == 0 {
				sound = audio{start: body, size: n}
			}
		case "id3 ", "ID3 ": // only useful without tags at the beginning
			if tag := findAudio(io.NewSectionReader(r, body, n), n); first.size == 0 && tag.start > 0 {
				first = audio{start: body, size: tag.start}
			}
		}
		at = body + n + n%2
	}
	if !mp3 || sound.size == 0 {
		return nil, errors.New("the sound was not found in this file")
	}
	return []audio{first, sound, {start: end, size: size - end}}, nil
}
