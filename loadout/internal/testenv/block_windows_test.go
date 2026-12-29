package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// A junction stands in for a directory symlink, because creating one needs no
// privilege.
func TestBlockRemoval(t *testing.T) {
	dir := t.TempDir()
	file, junction := filepath.Join(dir, "file"), filepath.Join(dir, "junction")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("cmd", "/c", "mklink", "/J", junction, t.TempDir()).CombinedOutput(); err != nil {
		t.Fatalf("mklink: %v: %s", err, output)
	}
	for _, path := range []string{file, junction} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			t.Run("blocked", func(t *testing.T) {
				BlockRemoval(t, path)
				if _, err := os.Lstat(path); err != nil {
					t.Errorf("Lstat: %v", err)
				}
				if path == junction {
					if _, err := os.Readlink(path); err != nil {
						t.Errorf("Readlink: %v", err)
					}
				}
				if err := os.Remove(path); err == nil {
					t.Error("Remove unexpectedly succeeded")
				}
			})
			if err := os.Remove(path); err != nil {
				t.Errorf("Remove after the block ended: %v", err)
			}
		})
	}
}
