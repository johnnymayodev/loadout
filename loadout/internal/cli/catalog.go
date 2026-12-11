package cli

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

// fetchTimeout caps the whole tarball request.
const fetchTimeout = 30 * time.Second

// sourceFlags are the --repo and --source options. Both are only valid for
// bare loadout and catalog. fromCheckout marks a source that was not
// given but found from the executable's path (see checkoutOf).
type sourceFlags struct {
	repo, source       string
	hasRepo, hasSource bool
	fromCheckout       bool
}

func (f sourceFlags) any() bool { return f.hasRepo || f.hasSource }

// extractSourceFlags removes --repo and --source (with a separate or
// =-joined value) from anywhere in args. A missing or repeated value, or an
// invalid repository, is an error.
func extractSourceFlags(args []string) ([]string, sourceFlags, error) {
	var flags sourceFlags
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		name, value, joined := strings.Cut(arg, "=")
		if name != "--repo" && name != "--source" {
			rest = append(rest, arg)
			continue
		}
		if !joined {
			if i+1 >= len(args) {
				return nil, flags, fmt.Errorf("missing value for %s", name)
			}
			i++
			value = args[i]
		}
		if value == "" {
			return nil, flags, fmt.Errorf("missing value for %s", name)
		}
		switch name {
		case "--repo":
			if flags.hasRepo {
				return nil, flags, errors.New("--repo given more than once")
			}
			if _, err := catalog.ParseRepo(value); err != nil {
				return nil, flags, err
			}
			flags.repo, flags.hasRepo = value, true
		default:
			if flags.hasSource {
				return nil, flags, errors.New("--source given more than once")
			}
			flags.source, flags.hasSource = value, true
		}
	}
	return rest, flags, nil
}

// acceptsSourceFlags reports whether the remaining arguments name a command
// that reads a source: bare loadout (with or without --all) or catalog.
func acceptsSourceFlags(rest []string) bool {
	switch {
	case len(rest) == 0:
		return true
	case len(rest) == 1:
		return rest[0] == "--all" || rest[0] == "catalog"
	case len(rest) == 2:
		return rest[0] == "catalog" && rest[1] == "--list"
	}
	return false
}

// offlineError marks a failed download, as opposed to a broken local source.
type offlineError struct{ err error }

func (e offlineError) Error() string { return e.err.Error() }
func (e offlineError) Unwrap() error { return e.err }

// errReported means the flow already printed what went wrong; the run exits
// 1 without another error line.
var errReported = errors.New("reported")

// openSource picks the source: --source if given, otherwise the --repo or
// configured repository downloaded as one tarball. A download failure is an
// offlineError.
func openSource(opts Options, cfg config.Config, flags sourceFlags) (*catalog.Source, error) {
	if flags.hasSource {
		return localSource(opts, flags.source)
	}
	repo, err := sourceRepo(cfg, flags)
	if err != nil {
		return nil, err
	}
	return fetchRepo(opts, repo)
}

// localSource opens the checkout at path, relative to the working directory.
func localSource(opts Options, path string) (*catalog.Source, error) {
	if !filepath.IsAbs(path) {
		path = filepath.Join(opts.Cwd, path)
	}
	path = filepath.Clean(path)
	if !isCheckout(path) {
		return nil, fmt.Errorf("not an agents checkout: %s (no %s or skills/)", path, harness.SourceFileName)
	}
	return catalog.LocalSource(path)
}

// sourceRepo is the --repo value, or the configured repository.
func sourceRepo(cfg config.Config, flags sourceFlags) (catalog.Repo, error) {
	spec := cfg.Repo
	if flags.hasRepo {
		spec = flags.repo
	}
	return catalog.ParseRepo(spec)
}

// fetchRepo downloads repo as one tarball. A failure is an offlineError.
func fetchRepo(opts Options, repo catalog.Repo) (*catalog.Source, error) {
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: fetchTimeout}
	}
	base := opts.CodeloadURL
	if base == "" {
		base = catalog.CodeloadURL
	}
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	src, err := catalog.FetchTarball(ctx, client, base, repo)
	if err != nil {
		return nil, offlineError{err}
	}
	return src, nil
}

// checkoutOf returns the agents checkout that holds exe as a committed
// binary, at <checkout>/loadout/bin/<name>, when that checkout has both
// the instructions file and skills/.
func checkoutOf(exe string) (string, bool) {
	if exe == "" {
		return "", false
	}
	bin := filepath.Dir(exe)
	if filepath.Base(bin) != "bin" || filepath.Base(filepath.Dir(bin)) != "loadout" {
		return "", false
	}
	root := filepath.Dir(filepath.Dir(bin))
	for _, name := range []string{harness.SourceFileName, "skills"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			return "", false
		}
	}
	return root, true
}

func isCheckout(path string) bool {
	for _, name := range []string{harness.SourceFileName, "skills"} {
		if _, err := os.Stat(filepath.Join(path, name)); err == nil {
			return true
		}
	}
	return false
}

// catalogListFlow prints every item in the source with its store state. When
// the source cannot be downloaded it prints the installed items, reports
// that it is offline on stderr, and fails.
func catalogListFlow(ctx harness.Context, p ui.Prompter, opts Options, cfg config.Config, flags sourceFlags) error {
	if _, err := store.LoadManifest(ctx.Store); err != nil {
		return err
	}

	src, err := openSource(opts, cfg, flags)
	var offline offlineError
	if errors.As(err, &offline) {
		entries, err := catalogEntries(ctx, nil)
		if err != nil {
			return err
		}
		rows, _ := catalogRows(entries)
		storePath := harness.DisplayPath(ctx.Store, ctx.Home)
		printCatalog(p, "Installed items: "+storePath, storePath, rows, nil)
		fmt.Fprintf(p.Err, "offline: %v; showing installed items only\n", offline.err)
		return errReported
	}
	if err != nil {
		return err
	}

	entries, err := catalogEntries(ctx, src)
	if err != nil {
		return err
	}
	rows, notes := catalogRows(entries)
	printCatalog(p, "Catalog: "+src.Label, src.Label, rows, notes)
	return nil
}

// printCatalog prints the table, or a one-line message when there are no
// rows.
func printCatalog(p ui.Prompter, title, where string, rows []ui.CatalogRow, notes []string) {
	if len(rows) == 0 {
		fmt.Fprintf(p.Out, "No items in %s.\n", where)
		return
	}
	fmt.Fprintln(p.Out, ui.RenderCatalogTable(title, rows, notes))
}

// catalogEntries merges the source items with the installed ones. src is nil
// when offline, which lists installed items only.
func catalogEntries(ctx harness.Context, src *catalog.Source) ([]ui.CatalogEntry, error) {
	manifest, err := store.LoadManifest(ctx.Store)
	if err != nil {
		return nil, err
	}
	var items []catalog.Item
	if src != nil {
		if items, err = src.Catalog(); err != nil {
			return nil, err
		}
	}
	offered := make(map[string]catalog.Item, len(items))
	all := append([]catalog.Item(nil), items...)
	for _, it := range items {
		offered[it.ID] = it
	}
	for _, e := range manifest.Items {
		if _, ok := offered[e.ID]; ok {
			continue
		}
		if it, ok := catalog.ItemFromID(e.ID); ok {
			all = append(all, it)
		}
	}
	catalog.SortItems(all)

	entries := make([]ui.CatalogEntry, 0, len(all))
	for _, it := range all {
		entry := ui.CatalogEntry{ID: it.ID, Name: it.Name, Group: it.Group}
		if it.Kind == catalog.Instructions {
			entry.Group = "instructions"
		}
		source, inSource := offered[it.ID]
		entry.Unavailable = source.Unavailable
		entry.Usage = source.Meta.Usage
		entry.Requires = source.Meta.Requires

		if installed, ok := manifest.Find(it.ID); ok {
			if it.Kind == catalog.Skill {
				mergeStoreMeta(&entry, ctx.Store)
			}
			entry.Installed = true
			entry.NotInSource = src != nil && !inSource
			entry.Update = inSource && source.Unavailable == "" && source.Hash != installed.Hash
			edited, err := store.HasLocalEdits(ctx.Store, installed)
			entry.LocalEdits = edited || err != nil
		} else {
			path, err := store.ItemPath(ctx.Store, it.ID)
			if err != nil {
				return nil, err
			}
			if _, err := os.Lstat(path); err == nil {
				entry.Unmanaged = true
			}
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

// mergeStoreMeta adds the installed copy's metadata to a skill entry: its
// usage note when the source has none, and its required skills, so a skill
// stays protected by what the store copy needs as well as what the source
// copy does.
func mergeStoreMeta(entry *ui.CatalogEntry, storeRoot string) {
	meta, err := skill.ReadMeta(os.DirFS(storeRoot), entry.ID)
	if err != nil {
		return
	}
	if entry.Usage == "" {
		entry.Usage = meta.Usage
	}
	for _, name := range meta.Requires {
		if !slices.Contains(entry.Requires, name) {
			entry.Requires = append(entry.Requires, name)
		}
	}
}

// catalogRows turns the entries into the --list table rows and notes.
func catalogRows(entries []ui.CatalogEntry) ([]ui.CatalogRow, []string) {
	var rows []ui.CatalogRow
	var unavailable, unmanaged []string
	for _, e := range entries {
		row := ui.CatalogRow{Item: e.Name, Group: e.Group, Installed: e.Installed, Update: e.Update, LocalEdits: e.LocalEdits}
		if e.Unavailable != "" {
			row.Item += " (unavailable)"
			unavailable = append(unavailable, e.ID+": "+e.Unavailable)
		}
		if e.NotInSource {
			row.UpdateText = "not in source"
		}
		if e.Unmanaged {
			unmanaged = append(unmanaged, e.ID+": present in the store but not managed (download adopts it if identical)")
		}
		rows = append(rows, row)
	}
	return rows, append(unavailable, unmanaged...)
}
