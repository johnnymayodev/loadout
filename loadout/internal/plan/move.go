package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// Relink repoints one harness symlink from the old store to the new one.
type Relink struct {
	Target   string // the harness symlink
	From, To string // its destination before and after
}

// MovePlan changes the store path from the Settings tab.
type MovePlan struct {
	From, To string
	// Exists is true when From exists and moves to To.
	Exists bool
	// Switch is why From stays where it is ("a git clone" or "a symlink"):
	// only the saved path changes, and links into From are left alone.
	Switch string
	// Links are every harness symlink into From, repointed into To.
	Links []Relink
}

// Move plans changing the store from ctx.Store to the absolute path to. It
// rejects a path inside the current store, or one that exists and is not an
// empty directory.
func Move(ctx harness.Context, to string) (MovePlan, error) {
	from := ctx.Store
	to = filepath.Clean(to)
	if !filepath.IsAbs(to) {
		return MovePlan{}, fmt.Errorf("store path must be absolute: %s", to)
	}
	if _, inside := relInside(from, to); inside {
		return MovePlan{}, fmt.Errorf("the new store path is inside the current store: %s", harness.DisplayPath(to, ctx.Home))
	}
	info, err := os.Lstat(to)
	switch {
	case harness.MissingPath(err):
	case err != nil:
		return MovePlan{}, err
	case !info.IsDir():
		return MovePlan{}, fmt.Errorf("the new store path exists and is not a directory: %s", harness.DisplayPath(to, ctx.Home))
	default:
		entries, err := os.ReadDir(to)
		if err != nil {
			return MovePlan{}, err
		}
		if len(entries) > 0 {
			return MovePlan{}, fmt.Errorf("the new store path is not empty: %s", harness.DisplayPath(to, ctx.Home))
		}
	}

	p := MovePlan{From: from, To: to}
	if p.Switch, err = store.Unusable(from); err != nil || p.Switch != "" {
		return p, err
	}
	if _, err := os.Lstat(from); err == nil {
		p.Exists = true
	} else if !harness.MissingPath(err) {
		return MovePlan{}, err
	}
	p.Links, err = storeLinks(ctx, from, to)
	return p, err
}

// relInside returns path relative to dir, and whether path is dir itself or
// below it.
func relInside(dir, path string) (string, bool) {
	rel, err := filepath.Rel(dir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return rel, true
}

// crossesFilesystems reports whether a rename failed because its two paths are
// on different filesystems. Go does not map the Windows error to EXDEV.
func crossesFilesystems(err error) bool {
	const errorNotSameDevice = syscall.Errno(17) // EEXIST on Unix
	return errors.Is(err, syscall.EXDEV) || (runtime.GOOS == "windows" && errors.Is(err, errorNotSameDevice))
}

// storeLinks finds every harness symlink into from: each instructions
// target and each entry of each skills directory.
func storeLinks(ctx harness.Context, from, to string) ([]Relink, error) {
	var targets []string
	for _, h := range ctx.Harnesses {
		if h.HasInstructions() {
			targets = append(targets, h.Target)
		}
		entries, err := os.ReadDir(h.SkillsDir)
		if err != nil && !harness.MissingPath(err) {
			return nil, err
		}
		for _, e := range entries {
			targets = append(targets, filepath.Join(h.SkillsDir, e.Name()))
		}
	}

	var links []Relink
	seen := make(map[string]bool)
	for _, target := range targets {
		if seen[target] {
			continue
		}
		seen[target] = true
		info, err := os.Lstat(target)
		if harness.MissingPath(err) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink == 0 {
			continue
		}
		dest, err := os.Readlink(target)
		if err != nil {
			return nil, err
		}
		if !filepath.IsAbs(dest) {
			dest = filepath.Join(filepath.Dir(target), dest)
		}
		dest = filepath.Clean(dest)
		rel, inside := relInside(from, dest)
		if !inside {
			continue
		}
		links = append(links, Relink{Target: target, From: dest, To: filepath.Join(to, rel)})
	}
	return links, nil
}

// ApplyMove moves the store, repoints the links, then calls save to record
// the new path. A failure at any step undoes the earlier ones. When the
// rename crosses filesystems, the store is copied and verified instead, and
// the old copy is removed only after save succeeds.
func ApplyMove(p MovePlan, ctx harness.Context, save func() error, stdout, stderr io.Writer) error {
	display := func(path string) string { return harness.DisplayPath(path, ctx.Home) }
	if p.Switch != "" {
		if err := save(); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "now using %s as the store\n", display(p.To))
		return nil
	}

	copied := false
	undoStore := func() error { return nil }
	if p.Exists {
		if err := os.MkdirAll(filepath.Dir(p.To), 0o777); err != nil {
			return err
		}
		// Move planned that To is absent or an empty directory; rename
		// cannot replace a directory on every system.
		if err := os.Remove(p.To); err != nil && !harness.MissingPath(err) {
			return err
		}
		err := rename(p.From, p.To)
		switch {
		case err == nil:
			fmt.Fprintf(stdout, "moved %s to %s\n", display(p.From), display(p.To))
			undoStore = func() error { return rename(p.To, p.From) }
		case crossesFilesystems(err):
			undoStore = func() error { return os.RemoveAll(p.To) }
			if err := copyStore(p.From, p.To); err != nil {
				return errors.Join(err, undoStore())
			}
			copied = true
			fmt.Fprintf(stdout, "copied %s to %s\n", display(p.From), display(p.To))
		default:
			return err
		}
	}

	var done []Relink
	undo := func(cause error) error {
		// The store goes back first: Windows makes a file or a directory
		// symlink depending on what its destination is.
		errs := []error{cause, undoStore()}
		for i := len(done) - 1; i >= 0; i-- {
			errs = append(errs, repoint(done[i].Target, done[i].From))
		}
		return errors.Join(errs...)
	}
	for _, link := range p.Links {
		if err := repoint(link.Target, link.To); err != nil {
			return undo(err)
		}
		done = append(done, link)
		fmt.Fprintf(stdout, "repointed %s\n", display(link.Target))
	}
	if err := save(); err != nil {
		return undo(err)
	}
	fmt.Fprintf(stdout, "saved the store path %s\n", display(p.To))

	if copied {
		if err := os.RemoveAll(p.From); err != nil {
			fmt.Fprintf(stderr, "could not remove the old store %s: %v\n", display(p.From), err)
		} else {
			fmt.Fprintf(stdout, "removed the old store %s\n", display(p.From))
		}
	}
	return nil
}

// repoint replaces the symlink at target with one to dest, through a
// temporary symlink and a rename so target is never missing. Windows cannot
// rename over a directory symlink, so there the old symlink is first moved
// aside, and put back if the swap fails.
func repoint(target, dest string) error {
	temp := filepath.Join(filepath.Dir(target), ".loadout-"+filepath.Base(target))
	os.Remove(temp)
	if err := os.Symlink(dest, temp); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		aside, err := tempSibling(target)
		if err != nil {
			return errors.Join(err, os.Remove(temp))
		}
		if err := rename(target, aside); err != nil {
			return errors.Join(err, os.Remove(temp))
		}
		if err := rename(temp, target); err != nil {
			return errors.Join(err, os.Remove(temp), rename(aside, target))
		}
		return os.Remove(aside)
	}
	if err := rename(temp, target); err != nil {
		os.Remove(temp)
		return err
	}
	return nil
}

// copyStore copies the tree at from to to, keeping symlinks as symlinks and
// the executable bit, then checks that both trees match.
func copyStore(from, to string) error {
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return err
		}
		dst := filepath.Join(to, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(dst, info.Mode().Perm()|0o700)
		case info.Mode()&fs.ModeSymlink != 0:
			dest, err := os.Readlink(path)
			if err != nil {
				return err
			}
			return os.Symlink(dest, dst)
		case info.Mode().IsRegular():
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(dst, data, info.Mode().Perm())
		}
		return fmt.Errorf("cannot copy %s: not a file, directory, or symlink", path)
	})
	if err != nil {
		return err
	}
	want, err := treeDigest(from)
	if err != nil {
		return err
	}
	got, err := treeDigest(to)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("the copy of the store does not match the original: %s", to)
	}
	return nil
}

// treeDigest hashes the tree at root: each entry's relative path, kind, and
// contents (file bytes or symlink destination).
func treeDigest(root string) (string, error) {
	b := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			fmt.Fprintf(b, "%s\x00d\x00", rel)
		case info.Mode()&fs.ModeSymlink != 0:
			dest, err := os.Readlink(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(b, "%s\x00l\x00%s\x00", rel, dest)
		default:
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(b, "%s\x00f%o\x00%d\x00%s", rel, info.Mode().Perm()&0o111, len(data), data)
		}
		return nil
	})
	return hex.EncodeToString(b.Sum(nil)), err
}
