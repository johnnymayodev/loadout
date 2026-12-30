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
	"strings"

	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/settings"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// StoreChange is one item in a store plan.
type StoreChange struct {
	ID   string
	Path string // where the item lives in the store
	// Item is the catalog item to install, adopt, or update from. It is the
	// zero value for deletes.
	Item catalog.Item
	// LocalEdits is true when an update or delete would discard changes made
	// to the store copy after it was installed.
	LocalEdits bool
	// Links are the managed harness links and copies a delete removes first.
	Links []linkTarget
	// Copies are the managed harness copies an update re-copies afterwards.
	Copies []linkTarget
	// Untouched are same-named harness destinations that are not managed
	// links into the item; a delete reports and keeps them.
	Untouched []string
	// Settings are the merges that follow an update of the settings file, or
	// the cleanups that come before its deletion.
	Settings []SettingsPlan
}

// StorePlan is the reviewed set of store changes from the Catalog tab.
type StorePlan struct {
	Store  string
	Source string // label recorded in the manifest for installs and updates
	source *catalog.Source

	Install  []StoreChange
	Adopt    []StoreChange // identical unmanaged copies recorded without copying
	Update   []StoreChange
	UpToDate []StoreChange
	Delete   []StoreChange
	// Skipped are installs whose destination already holds different,
	// unmanaged content; they are left untouched.
	Skipped []StoreChange
}

// StoreRequest names the item IDs to install, update, and delete.
type StoreRequest struct {
	Install, Update, Delete []string
}

// Store plans the requested store changes. src may be nil when only deletes
// are requested. Every harness is checked for links to deleted items,
// whether or not it is installed.
func Store(ctx harness.Context, src *catalog.Source, req StoreRequest) (StorePlan, error) {
	p := StorePlan{Store: ctx.Store}

	seen := make(map[string]bool)
	for _, ids := range [][]string{req.Install, req.Update, req.Delete} {
		for _, id := range ids {
			if seen[id] {
				return p, fmt.Errorf("item requested twice: %s; no changes made", id)
			}
			seen[id] = true
		}
	}

	manifest, err := store.LoadManifest(ctx.Store)
	if err != nil {
		return p, err
	}

	var items map[string]catalog.Item
	if len(req.Install) > 0 || len(req.Update) > 0 {
		if src == nil {
			return p, errors.New("no source to install or update from; no changes made")
		}
		p.Source = src.Label
		p.source = src
		list, err := src.Catalog()
		if err != nil {
			return p, err
		}
		items = make(map[string]catalog.Item, len(list))
		for _, it := range list {
			items[it.ID] = it
		}
	}
	sourceItem := func(id string) (catalog.Item, error) {
		it, ok := items[id]
		if !ok {
			return it, fmt.Errorf("not in the source catalog: %s; no changes made", id)
		}
		if it.Unavailable != "" {
			return it, fmt.Errorf("%s is unavailable: %s; no changes made", id, it.Unavailable)
		}
		return it, nil
	}

	for _, id := range req.Install {
		it, err := sourceItem(id)
		if err != nil {
			return p, err
		}
		if _, ok := manifest.Find(id); ok {
			return p, fmt.Errorf("already installed: %s; no changes made", id)
		}
		path, err := store.ItemPath(ctx.Store, id)
		if err != nil {
			return p, err
		}
		change := StoreChange{ID: id, Path: path, Item: it}
		if _, err := os.Lstat(path); err != nil {
			if !harness.MissingPath(err) {
				return p, err
			}
			p.Install = append(p.Install, change)
			continue
		}
		// A hash error (for example a symlink) means the content differs.
		if hash, err := store.Hash(path); err == nil && hash == it.Hash {
			p.Adopt = append(p.Adopt, change)
		} else {
			p.Skipped = append(p.Skipped, change)
		}
	}

	for _, id := range req.Update {
		it, err := sourceItem(id)
		if err != nil {
			return p, err
		}
		entry, ok := manifest.Find(id)
		if !ok {
			return p, fmt.Errorf("not installed: %s; no changes made", id)
		}
		change, err := installedChange(ctx.Store, entry)
		if err != nil {
			return p, err
		}
		change.Item = it
		if id == store.SettingsID {
			want, err := src.Settings()
			if err != nil {
				return p, err
			}
			if err := planItemSettings(ctx, Ledger{dir: ctx.Store, m: &manifest}, want, &change); err != nil {
				return p, err
			}
		}
		for _, c := range manifest.CopiesOf(id) {
			change.Copies = append(change.Copies, linkTarget{Source: change.Path, Target: c.Target, Directory: id != store.InstructionsID, Copy: true})
		}
		if it.Hash == entry.Hash && !change.LocalEdits {
			p.UpToDate = append(p.UpToDate, change)
			continue
		}
		p.Update = append(p.Update, change)
	}

	for _, id := range req.Delete {
		entry, ok := manifest.Find(id)
		if !ok {
			return p, fmt.Errorf("not installed: %s; no changes made", id)
		}
		change, err := installedChange(ctx.Store, entry)
		if err != nil {
			return p, err
		}
		if err := planDeleteLinks(ctx, Ledger{dir: ctx.Store, m: &manifest}, &change); err != nil {
			return p, err
		}
		if id == store.SettingsID {
			if err := planItemSettings(ctx, Ledger{dir: ctx.Store, m: &manifest}, nil, &change); err != nil {
				return p, err
			}
		}
		p.Delete = append(p.Delete, change)
	}

	return p, nil
}

func installedChange(storeDir string, entry store.Entry) (StoreChange, error) {
	path, err := store.ItemPath(storeDir, entry.ID)
	if err != nil {
		return StoreChange{}, err
	}
	edited, err := store.HasLocalEdits(storeDir, entry)
	if err != nil {
		// Content that cannot be hashed no longer matches what was installed.
		edited = true
	}
	return StoreChange{ID: entry.ID, Path: path, LocalEdits: edited}, nil
}

// planItemSettings plans the merge of want into every settings file the item
// is linked into, or the cleanup of those files when want is nil.
func planItemSettings(ctx harness.Context, ledger Ledger, want []settings.Value, change *StoreChange) error {
	for _, h := range harness.WithSettings(ctx.Harnesses) {
		if _, linked := ledger.m.FindMerge(h.Settings); !linked {
			continue
		}
		p, err := planSettings(ledger, h, want, false)
		if err != nil {
			return err
		}
		if !p.Empty() {
			change.Settings = append(change.Settings, p)
		}
	}
	return nil
}

// planDeleteLinks finds every harness destination that links to the item or
// holds a recorded copy of it.
func planDeleteLinks(ctx harness.Context, ledger Ledger, change *StoreChange) error {
	var targets []string
	if change.ID == store.SettingsID {
		return nil // merged, never linked
	}
	directory := change.ID != store.InstructionsID
	for _, h := range ctx.Harnesses {
		switch {
		case !directory && h.HasInstructions():
			targets = append(targets, h.Target)
		case directory:
			targets = append(targets, filepath.Join(h.SkillsDir, filepath.Base(change.Path)))
		}
	}

	seen := make(map[string]bool)
	for _, target := range targets {
		if seen[target] {
			continue
		}
		seen[target] = true
		status, err := ledger.Status(target, change.Path, false)
		if err != nil {
			return err
		}
		switch status.State {
		case harness.Managed:
			change.Links = append(change.Links, linkTarget{Source: change.Path, Target: target, Directory: directory, Copy: status.Copy})
		case harness.Absent:
		default:
			change.Untouched = append(change.Untouched, target)
		}
	}
	return nil
}

// rename is os.Rename; tests replace it to inject failures.
var rename = os.Rename

// ApplyStore applies p one item at a time: installs, adoptions, updates, then
// deletes. The manifest is saved after each item. When an item fails, only
// that item is rolled back; earlier items stay done and later items are not
// attempted.
func ApplyStore(p StorePlan, ctx harness.Context, stdout, stderr io.Writer) error {
	manifest, err := store.LoadManifest(p.Store)
	if err != nil {
		return err
	}

	type step struct {
		change StoreChange
		run    func(StoreChange, *store.Manifest) error
	}
	var steps []step
	add := func(changes []StoreChange, run func(StoreChange, *store.Manifest) error) {
		for _, c := range changes {
			steps = append(steps, step{c, run})
		}
	}
	add(p.Install, func(c StoreChange, m *store.Manifest) error { return applyInstall(p, c, m, ctx, stdout) })
	add(p.Adopt, func(c StoreChange, m *store.Manifest) error { return applyAdopt(p, c, m, ctx, stdout) })
	add(p.Update, func(c StoreChange, m *store.Manifest) error { return applyUpdate(p, c, m, ctx, stdout, stderr) })
	add(p.Delete, func(c StoreChange, m *store.Manifest) error { return applyDelete(p, c, m, ctx, stdout, stderr) })

	for _, s := range steps {
		if err := s.run(s.change, &manifest); err != nil {
			fmt.Fprintf(stderr, "stopped at %s; it was rolled back, earlier reported changes remain, and later items were not attempted.\n", s.change.ID)
			return err
		}
	}
	return nil
}

func applyInstall(p StorePlan, c StoreChange, m *store.Manifest, ctx harness.Context, stdout io.Writer) error {
	tmp, err := makeStoreTemp(p.Store)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	staged, err := stage(p, c, tmp)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(c.Path); err == nil {
		return fmt.Errorf("destination appeared after planning; refusing to overwrite: %s", c.Path)
	} else if !harness.MissingPath(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o777); err != nil {
		return err
	}
	if err := rename(staged, c.Path); err != nil {
		return err
	}
	if err := saveEntry(p, c, m); err != nil {
		os.RemoveAll(c.Path)
		return err
	}
	fmt.Fprintf(stdout, "installed %s\n", harness.DisplayPath(c.Path, ctx.Home))
	return nil
}

func applyAdopt(p StorePlan, c StoreChange, m *store.Manifest, ctx harness.Context, stdout io.Writer) error {
	if hash, err := store.Hash(c.Path); err != nil || hash != c.Item.Hash {
		return fmt.Errorf("destination changed after planning; refusing to adopt: %s", c.Path)
	}
	if err := saveEntry(p, c, m); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "adopted identical copy %s\n", harness.DisplayPath(c.Path, ctx.Home))
	return nil
}

// applyUpdate swaps in the new item, then re-copies its managed copies. A
// failed re-copy does not undo the update; it is reported, and a sync retries
// it.
func applyUpdate(p StorePlan, c StoreChange, m *store.Manifest, ctx harness.Context, stdout, stderr io.Writer) error {
	tmp, err := makeStoreTemp(p.Store)
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	staged, err := stage(p, c, tmp)
	if err != nil {
		return err
	}
	old := filepath.Join(tmp, "old")
	if err := rename(c.Path, old); err != nil {
		return err
	}
	if err := rename(staged, c.Path); err != nil {
		return restore(old, c.Path, err)
	}
	if err := saveEntry(p, c, m); err != nil {
		if rmErr := os.RemoveAll(c.Path); rmErr != nil {
			return errors.Join(err, rmErr)
		}
		return restore(old, c.Path, err)
	}
	fmt.Fprintf(stdout, "updated %s\n", harness.DisplayPath(c.Path, ctx.Home))

	ledger := Ledger{dir: p.Store, m: m}
	for _, item := range c.Copies {
		if err := syncTarget(item, ledger, ctx, stdout); err != nil {
			fmt.Fprintf(stderr, "could not re-copy %s: %v; run `loadout sync` to retry.\n", harness.DisplayPath(item.Target, ctx.Home), err)
		}
	}
	for _, merge := range c.Settings {
		if _, err := applySettings(merge, ledger, ctx, stdout); err != nil {
			fmt.Fprintf(stderr, "could not merge the settings: %v; run `loadout sync` to retry.\n", err)
		}
	}
	return nil
}

func applyDelete(p StorePlan, c StoreChange, m *store.Manifest, ctx harness.Context, stdout, stderr io.Writer) error {
	ledger := Ledger{dir: p.Store, m: m}
	var removed []linkTarget
	var undos []func() error
	relink := func(cause error) error {
		for _, undo := range undos {
			cause = errors.Join(cause, undo())
		}
		if len(removed) == 0 {
			return cause
		}
		return errors.Join(cause, createTargets(removed, ledger, ctx, stdout, stderr))
	}

	for _, link := range c.Links {
		status, err := ledger.Status(link.Target, link.Source, link.Copy)
		if err != nil {
			return relink(err)
		}
		if err := removeTarget(link, ledger, ctx, stdout); err != nil {
			return relink(err)
		}
		if status.State == harness.Managed {
			removed = append(removed, link)
		}
	}
	for _, cleanup := range c.Settings {
		undo, err := applySettings(cleanup, ledger, ctx, stdout)
		if err != nil {
			return relink(err)
		}
		undos = append(undos, undo)
	}
	for _, target := range c.Untouched {
		fmt.Fprintf(stdout, "left untouched (not a managed symlink): %s\n", harness.DisplayPath(target, ctx.Home))
	}

	tmp, err := makeStoreTemp(p.Store)
	if err != nil {
		return relink(err)
	}
	defer os.RemoveAll(tmp)

	old := filepath.Join(tmp, "old")
	if err := rename(c.Path, old); err != nil && !harness.MissingPath(err) {
		return relink(err)
	}
	next := m.WithoutItem(c.ID)
	if err := store.SaveManifest(p.Store, next); err != nil {
		return relink(restore(old, c.Path, err))
	}
	*m = next
	fmt.Fprintf(stdout, "deleted %s\n", harness.DisplayPath(c.Path, ctx.Home))

	// Remove the group and skills directories only when they are now empty.
	for dir := filepath.Dir(c.Path); dir != p.Store && strings.HasPrefix(dir, p.Store+string(filepath.Separator)); dir = filepath.Dir(dir) {
		if os.Remove(dir) != nil {
			break
		}
	}
	return nil
}

// stage materializes c.Item into tmp and checks it against the catalog hash.
func stage(p StorePlan, c StoreChange, tmp string) (string, error) {
	staged := filepath.Join(tmp, "new")
	if err := p.source.Materialize(c.Item, staged); err != nil {
		return "", err
	}
	hash, err := store.Hash(staged)
	if err != nil {
		return "", err
	}
	if hash != c.Item.Hash {
		return "", fmt.Errorf("source content changed after planning: %s", c.ID)
	}
	return staged, nil
}

// restore moves the old copy back after a failed swap and returns cause.
func restore(old, path string, cause error) error {
	if _, err := os.Lstat(old); harness.MissingPath(err) {
		return cause
	}
	if err := rename(old, path); err != nil {
		return errors.Join(cause, fmt.Errorf("could not restore %s; the previous copy is at %s: %w", path, old, err))
	}
	return cause
}

func saveEntry(p StorePlan, c StoreChange, m *store.Manifest) error {
	next := m.WithoutItem(c.ID)
	next.Items = append(next.Items, store.Entry{ID: c.ID, Source: p.Source, Hash: c.Item.Hash})
	if err := store.SaveManifest(p.Store, next); err != nil {
		return err
	}
	*m = next
	return nil
}

// makeStoreTemp creates <store>/.tmp-<random>, on the store's filesystem so
// renames into place are atomic.
func makeStoreTemp(storeDir string) (string, error) {
	if err := os.MkdirAll(storeDir, 0o777); err != nil {
		return "", err
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return "", err
	}
	dir := filepath.Join(storeDir, ".tmp-"+hex.EncodeToString(suffix[:]))
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", fmt.Errorf("temporary directory already exists: %s", dir)
		}
		return "", err
	}
	return dir, nil
}
