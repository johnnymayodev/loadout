package plan

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// Status is how a harness destination relates to the store item it should
// hold. State is harness.Managed for a symlink to the item and for a copy
// that loadout recorded in the store manifest; Symlink, Path, and Absent mean
// what they mean for harness.TargetState.
type Status struct {
	State harness.State
	// Copy is true when the managed entry is a copy rather than a symlink.
	Copy bool
	// Stale is true when the managed entry needs a sync: it is not in the
	// form its harness uses, or it is a copy whose content no longer matches
	// the store item.
	Stale bool
	// Edited is true when a managed copy changed after loadout wrote it.
	Edited bool
}

// Synced reports whether the destination is managed and needs no sync.
func (s Status) Synced() bool { return s.State == harness.Managed && !s.Stale }

// Ledger classifies harness destinations against the store manifest, which
// records the copies loadout wrote, and keeps that record up to date as
// copies are written and removed.
type Ledger struct {
	dir string
	m   *store.Manifest
}

// LoadLedger reads the manifest in storeDir.
func LoadLedger(storeDir string) (Ledger, error) {
	m, err := store.LoadManifest(storeDir)
	if err != nil {
		return Ledger{}, err
	}
	return Ledger{dir: storeDir, m: &m}, nil
}

// Status classifies target, which should hold source in the form copy
// selects. A symlink to source and a recorded copy are both managed; a
// managed entry in the other form, or a copy whose content differs from
// source, is stale. A source that cannot be hashed makes any copy stale.
func (l Ledger) Status(target, source string, copy bool) (Status, error) {
	state, err := harness.TargetState(target, source)
	if err != nil {
		return Status{}, err
	}
	switch state {
	case harness.Managed:
		return Status{State: harness.Managed, Stale: copy}, nil
	case harness.Path:
	default:
		return Status{State: state}, nil
	}

	record, ok := l.m.FindCopy(target)
	if !ok {
		return Status{State: harness.Path}, nil
	}
	status := Status{State: harness.Managed, Copy: true, Stale: !copy}
	hash, err := store.Hash(target)
	if err != nil {
		// A copy that cannot be hashed was changed into something else.
		status.Stale, status.Edited = true, true
		return status, nil
	}
	status.Edited = hash != record.Hash
	if id, ok := store.ItemID(l.dir, source); !ok || id != record.ID {
		status.Stale = true
		return status, nil
	}
	if sourceHash, err := store.Hash(source); err != nil || sourceHash != hash {
		status.Stale = true
	}
	return status, nil
}

// record saves that target holds a copy of source with the given hash.
func (l Ledger) record(target, source, hash string) error {
	id, ok := store.ItemID(l.dir, source)
	if !ok {
		return fmt.Errorf("copy source is not a store item: %s", source)
	}
	next := l.m.WithCopy(store.Copy{Target: target, ID: id, Hash: hash})
	if err := store.SaveManifest(l.dir, next); err != nil {
		return err
	}
	*l.m = next
	return nil
}

// forget removes the record of a copy at target.
func (l Ledger) forget(target string) error {
	if _, ok := l.m.FindCopy(target); !ok {
		return nil
	}
	next := l.m.WithoutCopy(target)
	if err := store.SaveManifest(l.dir, next); err != nil {
		return err
	}
	*l.m = next
	return nil
}

// tempSibling returns an unused hidden path beside target, on the same
// filesystem so a rename into place is atomic.
func tempSibling(target string) (string, error) {
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(target), ".loadout-"+hex.EncodeToString(suffix[:])), nil
}

// stageCopy copies source beside target and checks the copy against the
// source's current hash. It returns the staged path and the hash; the caller
// renames the staged copy into place or removes it.
func stageCopy(source, target string) (staged, hash string, err error) {
	staged, err = tempSibling(target)
	if err != nil {
		return "", "", err
	}
	if err := copyTree(source, staged); err != nil {
		os.RemoveAll(staged)
		return "", "", err
	}
	hash, err = store.Hash(staged)
	if err == nil {
		var sourceHash string
		sourceHash, err = store.Hash(source)
		if err == nil && sourceHash != hash {
			err = fmt.Errorf("store item changed while it was copied: %s", source)
		}
	}
	if err != nil {
		os.RemoveAll(staged)
		return "", "", err
	}
	return staged, hash, nil
}

// copyTree copies the regular file or directory tree at source to dest,
// which must not exist. Executable files stay executable; other permission
// bits come from the umask. Symlinks and special files are errors.
func copyTree(source, dest string) error {
	return filepath.WalkDir(source, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, path)
		if err != nil {
			return err
		}
		to := filepath.Join(dest, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return os.Mkdir(to, 0o777)
		case info.Mode().IsRegular():
			perm := fs.FileMode(0o666)
			if info.Mode().Perm()&0o111 != 0 {
				perm = 0o777
			}
			return copyFile(path, to, perm)
		default:
			return fmt.Errorf("cannot copy %s: not a regular file or directory", path)
		}
	})
}

func copyFile(from, to string, perm fs.FileMode) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// placeCopy copies item.Source to the absent item.Target and records it.
func placeCopy(item linkTarget, l Ledger) error {
	staged, hash, err := stageCopy(item.Source, item.Target)
	if err != nil {
		return err
	}
	defer os.RemoveAll(staged)
	if _, err := os.Lstat(item.Target); err == nil {
		return fmt.Errorf("destination appeared after planning; refusing to overwrite: %s", item.Target)
	} else if !harness.MissingPath(err) {
		return err
	}
	if err := rename(staged, item.Target); err != nil {
		return err
	}
	if err := l.record(item.Target, item.Source, hash); err != nil {
		return errors.Join(err, os.RemoveAll(item.Target))
	}
	return nil
}

// syncTarget replaces a stale managed destination with a fresh symlink or
// copy, in the form item.Copy selects. The old entry is moved aside first and
// put back if the swap fails.
func syncTarget(item linkTarget, l Ledger, ctx harness.Context, stdout io.Writer) error {
	status, err := l.Status(item.Target, item.Source, item.Copy)
	if err != nil {
		return err
	}
	display := harness.DisplayPath(item.Target, ctx.Home)
	if status.State != harness.Managed {
		return fmt.Errorf("destination changed after planning; refusing to overwrite: %s", item.Target)
	}
	if !status.Stale {
		fmt.Fprintf(stdout, "already in sync %s\n", display)
		return nil
	}
	if err := assertLinkSource(item); err != nil {
		return err
	}

	var fresh, hash string
	if item.Copy {
		fresh, hash, err = stageCopy(item.Source, item.Target)
		if err != nil {
			return err
		}
	} else {
		fresh, err = tempSibling(item.Target)
		if err != nil {
			return err
		}
		if err := os.Symlink(item.Source, fresh); err != nil {
			return err
		}
	}
	defer os.RemoveAll(fresh)

	aside, err := tempSibling(item.Target)
	if err != nil {
		return err
	}
	if err := rename(item.Target, aside); err != nil {
		return err
	}
	putBack := func(cause error) error {
		if err := rename(aside, item.Target); err != nil {
			return errors.Join(cause, fmt.Errorf("could not restore %s; the previous entry is at %s: %w", item.Target, aside, err))
		}
		return cause
	}
	if err := rename(fresh, item.Target); err != nil {
		return putBack(err)
	}
	if item.Copy {
		err = l.record(item.Target, item.Source, hash)
	} else {
		err = l.forget(item.Target)
	}
	if err != nil {
		if rmErr := os.RemoveAll(item.Target); rmErr != nil {
			return errors.Join(err, rmErr)
		}
		return putBack(err)
	}
	// RemoveAll on a symlink removes only the link.
	if err := os.RemoveAll(aside); err != nil {
		return err
	}

	switch {
	case item.Copy && status.Copy:
		fmt.Fprintf(stdout, "re-copied %s\n", display)
	case item.Copy:
		fmt.Fprintf(stdout, "replaced managed symlink with a copy %s\n", display)
	default:
		fmt.Fprintf(stdout, "replaced managed copy with a symlink %s\n", display)
	}
	return nil
}

// syncTargets syncs every item, stopping at the first failure.
func syncTargets(items []linkTarget, l Ledger, ctx harness.Context, stdout, stderr io.Writer) error {
	for _, item := range items {
		if err := syncTarget(item, l, ctx, stdout); err != nil {
			fmt.Fprintf(stderr, "stopped at %s; it was left as it was, earlier reported changes remain, and later destinations were not attempted.\n", item.Target)
			return err
		}
	}
	return nil
}
