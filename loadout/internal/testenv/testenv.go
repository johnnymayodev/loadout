// Package testenv lets tests written with Unix paths and symlinks run on
// Windows too. Only tests import it.
package testenv

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// Path turns an absolute slash-separated path into one that is absolute on
// this system: on Windows, "/home/user" becomes `C:\home\user`.
func Path(path string) string {
	if runtime.GOOS == "windows" {
		return "C:" + filepath.FromSlash(path)
	}
	return path
}

// LinkModes returns the copy overrides that give the harnesses with these IDs
// the same defaults on every system: symlinks, except for Antigravity. Windows
// otherwise copies everywhere. It returns nil where no override is needed.
func LinkModes(ids []string) map[string]bool {
	if runtime.GOOS != "windows" {
		return nil
	}
	modes := make(map[string]bool, len(ids))
	for _, id := range ids {
		modes[id] = id == "antigravity"
	}
	return modes
}

// NeedsSymlinks skips the test when this user cannot create symlinks, which
// on Windows takes Developer Mode or an elevated shell.
func NeedsSymlinks(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "windows" {
		return
	}
	if err := os.Symlink("target", filepath.Join(t.TempDir(), "link")); err != nil {
		t.Skipf("cannot create symlinks here (enable Developer Mode): %v", err)
	}
}

// Symlink creates a symlink at link, or skips the test when this user cannot
// create symlinks.
func Symlink(t *testing.T, target, link string) {
	t.Helper()
	NeedsSymlinks(t)
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}
