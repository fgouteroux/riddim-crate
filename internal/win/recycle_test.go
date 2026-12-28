package win

import (
	"testing"

	"riddim-crate/internal/disk"
)

func TestBinRoom(t *testing.T) {
	room, err := BinRoom(disk.Of(t.TempDir()))
	t.Logf("%.1f GB %v", float64(room)/(1<<30), err)
	if err == nil && room < 0 {
		t.Error(room)
	}
}
