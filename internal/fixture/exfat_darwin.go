package fixture

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// ExFAT gives a small virtual disk with the format of most external drives.
func ExFAT(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	image, mount := filepath.Join(dir, "disk.dmg"), filepath.Join(dir, "disk")
	if err := os.Mkdir(mount, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"create", "-quiet", "-size", "100m", "-fs", "ExFAT", "-volname", "TEST", image},
		{"attach", "-quiet", "-nobrowse", "-mountpoint", mount, image},
	} {
		if out, err := exec.Command("/usr/bin/hdiutil", args...).CombinedOutput(); err != nil {
			t.Skipf("no virtual disk: %v %s", err, out)
		}
	}
	t.Cleanup(func() { exec.Command("/usr/bin/hdiutil", "detach", "-quiet", "-force", mount).Run() })
	return mount
}
