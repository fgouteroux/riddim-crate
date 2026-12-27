package win

import (
	"path/filepath"
	"testing"
)

func TestBinRoom(t *testing.T) {
	room, err := BinRoom(filepath.VolumeName(t.TempDir()))
	t.Logf("%.1f GB %v", float64(room)/(1<<30), err)
	if err == nil && (room < 0 || room > 1<<44) {
		t.Error(room)
	}
}
