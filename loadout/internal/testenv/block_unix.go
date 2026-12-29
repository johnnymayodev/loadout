//go:build !windows

package testenv

import (
	"os"
	"path/filepath"
	"testing"
)

// BlockRemoval makes removing path fail until the test ends.
func BlockRemoval(t *testing.T, path string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("running as root; permission checks do not apply")
	}
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
}
