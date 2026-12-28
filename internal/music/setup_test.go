package music

import (
	"os"
	"testing"

	"riddim-crate/internal/fixture"
)

func TestMain(m *testing.M) {
	fixture.RealTemp()
	os.Exit(m.Run())
}
