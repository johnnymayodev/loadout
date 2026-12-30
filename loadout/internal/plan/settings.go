package plan

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/settings"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// SettingsPlan is the planned merge into, or cleanup of, one harness's
// settings file. It holds the exact bytes to write, computed from the exact
// bytes read, so what is reviewed is what is written.
type SettingsPlan struct {
	HarnessName string
	Target      string // the harness's settings file
	Result      settings.Result
	// Unlink is true when the plan removes loadout's settings.
	Unlink bool

	file   settingsFile
	record *store.Merge // what the manifest records afterwards; nil forgets it
	// recordChanged is true when the manifest changes, even if the file
	// does not.
	recordChanged bool
}

// Empty reports whether the plan changes nothing.
func (p SettingsPlan) Empty() bool { return !p.Result.Changed && !p.recordChanged }

// settingsFile is a settings file as it was read.
type settingsFile struct {
	path string // the file itself, after following a symlink
	data []byte // nil when the file does not exist
}

// readSettings reads the settings file at target. A symlink is followed, so
// the file it points at is the one that is later replaced.
func readSettings(target string) (settingsFile, error) {
	file := settingsFile{path: target}
	info, err := os.Lstat(target)
	if err != nil {
		if harness.MissingPath(err) {
			return file, nil
		}
		return file, err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		if file.path, err = filepath.EvalSymlinks(target); err != nil {
			if harness.MissingPath(err) {
				return file, errors.New("it is a broken symlink")
			}
			return file, err
		}
		if info, err = os.Stat(file.path); err != nil {
			return file, err
		}
	}
	if !info.Mode().IsRegular() {
		return file, errors.New("it is not a regular file")
	}
	file.data, err = os.ReadFile(file.path)
	return file, err
}

// planSettings computes the merge of want into h's settings file. No wanted
// values means unlink: it removes what loadout added.
func planSettings(ledger Ledger, h harness.Harness, want []settings.Value, replace bool) (SettingsPlan, error) {
	p := SettingsPlan{HarnessName: h.Name, Target: h.Settings, Unlink: want == nil}
	fail := func(err error) (SettingsPlan, error) {
		return SettingsPlan{}, fmt.Errorf("cannot change %s: %w; no changes made", h.Settings, err)
	}
	var err error
	if p.file, err = readSettings(h.Settings); err != nil {
		return fail(err)
	}
	record, recorded := ledger.m.FindMerge(h.Settings)
	if p.Unlink && (!recorded || p.file.data == nil) {
		// Nothing of loadout's is in the file; at most a record is left.
		p.recordChanged = recorded
		return p, nil
	}
	if p.Result, err = settings.Merge(p.file.data, want, record.Values, replace); err != nil {
		return fail(err)
	}
	if p.Unlink {
		p.recordChanged = true
		return p, nil
	}
	p.record = &store.Merge{Target: h.Settings, Values: p.Result.Owned}
	p.recordChanged = !recorded || !settings.SameValues(record.Values, p.Result.Owned)
	return p, nil
}

// storeSettings reads the installed settings from the store.
func storeSettings(storeDir string) ([]settings.Value, error) {
	path, err := store.ItemPath(storeDir, store.SettingsID)
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	want, err := settings.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w; no changes made", path, err)
	}
	return want, nil
}

// SettingsLink plans merging the store's settings into h's settings file.
// Values that are already there with another value are conflicts, which are
// left alone unless replace is true.
func SettingsLink(ctx harness.Context, h harness.Harness, replace bool) (SettingsPlan, error) {
	ledger, err := LoadLedger(ctx.Store)
	if err != nil {
		return SettingsPlan{}, err
	}
	want, err := storeSettings(ctx.Store)
	if err != nil {
		return SettingsPlan{}, err
	}
	return planSettings(ledger, h, want, replace)
}

// SettingsUnlink plans removing the values loadout added to h's settings
// file and that are unchanged since.
func SettingsUnlink(ctx harness.Context, h harness.Harness) (SettingsPlan, error) {
	ledger, err := LoadLedger(ctx.Store)
	if err != nil {
		return SettingsPlan{}, err
	}
	return planSettings(ledger, h, nil, false)
}

// SettingsLinked reports whether the store's settings are linked into h.
func SettingsLinked(ctx harness.Context, h harness.Harness) (bool, error) {
	ledger, err := LoadLedger(ctx.Store)
	if err != nil {
		return false, err
	}
	_, linked := ledger.m.FindMerge(h.Settings)
	return linked, nil
}

// SettingsSync plans a merge for every harness whose linked settings file no
// longer holds what the store does. Conflicts alone need no sync.
func SettingsSync(ctx harness.Context) ([]SettingsPlan, error) {
	installed, err := store.LoadInstalled(ctx.Store)
	if err != nil || !installed.Settings {
		return nil, err
	}
	var plans []SettingsPlan
	for _, h := range harness.WithSettings(ctx.Harnesses) {
		linked, err := SettingsLinked(ctx, h)
		if err != nil {
			return nil, err
		}
		if !linked {
			continue
		}
		p, err := SettingsLink(ctx, h, false)
		if err != nil {
			return nil, err
		}
		if p.Result.Changed {
			plans = append(plans, p)
		}
	}
	return plans, nil
}

// ApplySettings carries out p, logging progress to stdout.
func ApplySettings(p SettingsPlan, ctx harness.Context, stdout io.Writer) error {
	ledger, err := LoadLedger(ctx.Store)
	if err != nil {
		return err
	}
	_, err = applySettings(p, ledger, ctx, stdout)
	return err
}

// applySettings writes the file, then the manifest. If the manifest cannot be
// saved, the file is put back. undo reverts both.
func applySettings(p SettingsPlan, ledger Ledger, ctx harness.Context, stdout io.Writer) (undo func() error, err error) {
	before := *ledger.m
	undoFile := func() error { return nil }
	display := harness.DisplayPath(p.Target, ctx.Home)
	if p.Result.Changed {
		created := p.file.data == nil
		written, err := replaceSettings(p.Target, p.file, p.Result.Data)
		if err != nil {
			return nil, err
		}
		undoFile = func() error {
			if created {
				return os.Remove(written.path)
			}
			_, err := replaceSettings(p.Target, written, p.file.data)
			return err
		}
	}
	if p.recordChanged {
		next := before.WithoutMerge(p.Target)
		if p.record != nil {
			next = before.WithMerge(*p.record)
		}
		if err := store.SaveManifest(ledger.dir, next); err != nil {
			return nil, errors.Join(err, undoFile())
		}
		*ledger.m = next
	}

	switch {
	case p.Result.Changed && p.Unlink:
		fmt.Fprintf(stdout, "removed loadout's settings from %s\n", display)
	case p.Result.Changed:
		fmt.Fprintf(stdout, "merged settings into %s\n", display)
	case p.Unlink:
		fmt.Fprintf(stdout, "unlinked settings; %s is unchanged\n", display)
	default:
		fmt.Fprintf(stdout, "linked settings; %s is unchanged\n", display)
	}
	return func() error {
		err := undoFile()
		if saveErr := store.SaveManifest(ledger.dir, before); saveErr != nil {
			return errors.Join(err, saveErr)
		}
		*ledger.m = before
		return err
	}, nil
}

// replaceSettings writes data over the settings file, which must still be
// what old says. The new content is written beside the file and renamed over
// it, so a reader sees the old file or the new one, never part of one. The
// file keeps its permissions, and a symlink at target stays.
func replaceSettings(target string, old settingsFile, data []byte) (settingsFile, error) {
	unchanged := func() error {
		now, err := readSettings(target)
		if err != nil {
			return err
		}
		if now.path != old.path || (now.data == nil) != (old.data == nil) || !bytes.Equal(now.data, old.data) {
			return fmt.Errorf("%s changed after planning; it was left as it is, so run this again", target)
		}
		return nil
	}
	if err := unchanged(); err != nil {
		return old, err
	}

	// An existing file's content can be private, so the new one starts
	// private and gets the old permissions once it is complete.
	perm := fs.FileMode(0o600)
	if old.data == nil {
		perm = 0o666
		if _, err := mkdirParents(filepath.Dir(old.path)); err != nil {
			return old, err
		}
	}
	staged, err := tempSibling(old.path)
	if err != nil {
		return old, err
	}
	out, err := os.OpenFile(staged, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return old, err
	}
	defer os.Remove(staged) // a no-op once it is renamed into place
	_, err = out.Write(data)
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return old, err
	}
	if old.data != nil {
		info, err := os.Stat(old.path)
		if err != nil {
			return old, err
		}
		if err := os.Chmod(staged, info.Mode().Perm()); err != nil {
			return old, err
		}
	}
	if err := unchanged(); err != nil {
		return old, err
	}
	if err := rename(staged, old.path); err != nil {
		return old, err
	}
	return settingsFile{path: old.path, data: data}, nil
}

// RenderSettingsPlan renders a settings plan for review, without a trailing
// newline. ApplySettings makes exactly the changes listed here.
func RenderSettingsPlan(p SettingsPlan, ctx harness.Context) string {
	return joinLines(append(settingsLines(p, ctx), "  Everything else in the file stays as it is."))
}

// settingsLines renders the plan without its closing note.
func settingsLines(p SettingsPlan, ctx harness.Context) []string {
	display := harness.DisplayPath(p.Target, ctx.Home)
	lines := []string{"Settings plan: " + display}
	if !harness.SamePath(p.file.path, p.Target) {
		lines = append(lines, "  A symlink; the file it points at changes: "+harness.DisplayPath(p.file.path, ctx.Home))
	}
	if p.file.data == nil && p.Result.Changed {
		lines = append(lines, "  The file does not exist yet and will be created.")
	}
	section := func(title string, n int, item func(int) string) {
		if n == 0 {
			return
		}
		lines = append(lines, "  "+title)
		for i := range n {
			lines = append(lines, "    "+item(i))
		}
	}
	r := p.Result
	section("Add:", len(r.Add), func(i int) string { return r.Add[i].String() })
	section("Update (loadout added the old value):", len(r.Update), func(i int) string { return r.Update[i].String() })
	section("REPLACE your own value, which is not kept:", len(r.Replace), func(i int) string { return r.Replace[i].String() })
	section("Remove (loadout added these):", len(r.Remove), func(i int) string { return r.Remove[i].String() })
	section("Already set:", len(r.Present), func(i int) string { return r.Present[i].String() })
	section("CONFLICT, left as it is (`loadout settings link --replace` replaces it):", len(r.Conflicts), func(i int) string { return r.Conflicts[i].Conflict() })
	section("Leave (changed since loadout added it):", len(r.Kept), func(i int) string { return r.Kept[i].String() })
	if !r.Changed {
		lines = append(lines, "  The file does not change.")
	}
	return lines
}
