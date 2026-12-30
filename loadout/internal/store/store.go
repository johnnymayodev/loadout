// Package store reads and writes the managed store's manifest and hashes the
// content of installed items. The manifest lists every item loadout
// installed, so the tool only ever overwrites or deletes those items and never
// touches a hand-made file in the store.
package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/settings"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
)

// ManifestName is the manifest file at the root of the store.
const ManifestName = ".loadout.json"

// InstructionsID is the item ID of the global instructions file.
const InstructionsID = "instructions"

// SettingsID is the item ID of the Claude Code settings file.
const SettingsID = harness.SettingsFileName

// Entry records one installed item.
type Entry struct {
	// ID is InstructionsID, SettingsID, or "skills/<group>/<name>".
	ID string `json:"id"`
	// Source is "<owner>/<repo>@<commit>" or "local:<path>".
	Source string `json:"source"`
	// Hash is the item's content hash when it was installed.
	Hash string `json:"hash"`
}

// Copy records one copy of an item that loadout wrote into a harness. Only
// recorded copies are ever overwritten or removed; any other file or
// directory at a harness destination is left alone.
type Copy struct {
	// Target is the absolute harness destination.
	Target string `json:"target"`
	// ID is the item the copy was made from.
	ID string `json:"id"`
	// Hash is the content hash of what loadout wrote. A copy that no longer
	// matches it was edited in place.
	Hash string `json:"hash"`
}

// Merge records the settings that loadout merged into a harness's settings
// file. Only recorded values are ever updated or removed, and only while the
// file still holds them unchanged.
type Merge struct {
	// Target is the absolute path of the harness's settings file.
	Target string `json:"target"`
	// Values are the values and objects loadout added (settings.Result.Owned).
	// It is empty when the file already had every setting.
	Values []settings.Value `json:"values"`
}

// Manifest is the store's record of installed items, of the copies made
// from them, and of the settings merged into harness settings files.
type Manifest struct {
	Items  []Entry `json:"items"`
	Copies []Copy  `json:"copies,omitempty"`
	Merges []Merge `json:"merges,omitempty"`
}

// FindMerge returns the settings recorded for the settings file at target.
func (m Manifest) FindMerge(target string) (Merge, bool) {
	for _, r := range m.Merges {
		if harness.SamePath(r.Target, target) {
			return r, true
		}
	}
	return Merge{}, false
}

// WithMerge returns m with r recorded, replacing any record of its target.
func (m Manifest) WithMerge(r Merge) Manifest {
	if r.Values == nil {
		r.Values = []settings.Value{}
	}
	next := m.WithoutMerge(r.Target)
	next.Merges = append(next.Merges, r)
	return next
}

// WithoutMerge returns m without a record of the settings file at target.
func (m Manifest) WithoutMerge(target string) Manifest {
	next := Manifest{Items: m.Items, Copies: m.Copies}
	for _, r := range m.Merges {
		if !harness.SamePath(r.Target, target) {
			next.Merges = append(next.Merges, r)
		}
	}
	return next
}

// FindCopy returns the copy recorded at target.
func (m Manifest) FindCopy(target string) (Copy, bool) {
	for _, c := range m.Copies {
		if harness.SamePath(c.Target, target) {
			return c, true
		}
	}
	return Copy{}, false
}

// CopiesOf returns the copies recorded for the item with the given ID.
func (m Manifest) CopiesOf(id string) []Copy {
	var copies []Copy
	for _, c := range m.Copies {
		if c.ID == id {
			copies = append(copies, c)
		}
	}
	return copies
}

// WithCopy returns m with c recorded, replacing any copy at the same target.
func (m Manifest) WithCopy(c Copy) Manifest {
	next := m.WithoutCopy(c.Target)
	next.Copies = append(next.Copies, c)
	return next
}

// WithoutCopy returns m without a copy at target.
func (m Manifest) WithoutCopy(target string) Manifest {
	next := Manifest{Items: m.Items, Merges: m.Merges}
	for _, c := range m.Copies {
		if !harness.SamePath(c.Target, target) {
			next.Copies = append(next.Copies, c)
		}
	}
	return next
}

// WithoutItem returns m without the item with the given ID. Its copies stay
// recorded until they are removed.
func (m Manifest) WithoutItem(id string) Manifest {
	next := Manifest{Copies: m.Copies, Merges: m.Merges}
	for _, e := range m.Items {
		if e.ID != id {
			next.Items = append(next.Items, e)
		}
	}
	return next
}

// Find returns the entry with the given ID.
func (m Manifest) Find(id string) (Entry, bool) {
	for _, e := range m.Items {
		if e.ID == id {
			return e, true
		}
	}
	return Entry{}, false
}

// LoadManifest reads the manifest in storeDir. A missing manifest is an empty
// one. Every entry ID is validated, so a tampered manifest cannot name a path
// outside the store.
func LoadManifest(storeDir string) (Manifest, error) {
	path := filepath.Join(storeDir, ManifestName)
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, nil
	}
	if err != nil {
		return Manifest{}, fmt.Errorf("read store manifest %s: %w", path, err)
	}

	var m Manifest
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&m); err != nil {
		return Manifest{}, fmt.Errorf("parse store manifest %s: %w", path, err)
	}
	seen := make(map[string]bool, len(m.Items))
	for _, e := range m.Items {
		if _, err := ItemPath(storeDir, e.ID); err != nil {
			return Manifest{}, fmt.Errorf("store manifest %s: %w", path, err)
		}
		if seen[e.ID] {
			return Manifest{}, fmt.Errorf("store manifest %s: duplicate item %q", path, e.ID)
		}
		seen[e.ID] = true
	}
	targets := make(map[string]bool, len(m.Copies))
	for _, c := range m.Copies {
		if !filepath.IsAbs(c.Target) || filepath.Clean(c.Target) != c.Target {
			return Manifest{}, fmt.Errorf("store manifest %s: copy target must be a clean absolute path: %q", path, c.Target)
		}
		if _, err := ItemPath(storeDir, c.ID); err != nil {
			return Manifest{}, fmt.Errorf("store manifest %s: %w", path, err)
		}
		if targets[c.Target] {
			return Manifest{}, fmt.Errorf("store manifest %s: duplicate copy %q", path, c.Target)
		}
		targets[c.Target] = true
	}
	merged := make(map[string]bool, len(m.Merges))
	for _, r := range m.Merges {
		if !filepath.IsAbs(r.Target) || filepath.Clean(r.Target) != r.Target {
			return Manifest{}, fmt.Errorf("store manifest %s: settings target must be a clean absolute path: %q", path, r.Target)
		}
		if merged[r.Target] {
			return Manifest{}, fmt.Errorf("store manifest %s: duplicate settings target %q", path, r.Target)
		}
		merged[r.Target] = true
		for _, v := range r.Values {
			if len(v.Path) == 0 || len(v.Value) == 0 {
				return Manifest{}, fmt.Errorf("store manifest %s: incomplete setting for %q", path, r.Target)
			}
		}
	}
	return m, nil
}

// SaveManifest writes m to storeDir through a temporary file and a rename.
func SaveManifest(storeDir string, m Manifest) error {
	if m.Items == nil {
		m.Items = []Entry{}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return config.WriteFileAtomic(filepath.Join(storeDir, ManifestName), append(data, '\n'))
}

// ItemPath returns where the item with the given ID lives in storeDir. It
// rejects any ID that is not InstructionsID, SettingsID, or
// "skills/<group>/<name>" with plain path components.
func ItemPath(storeDir, id string) (string, error) {
	if id == InstructionsID {
		return filepath.Join(storeDir, harness.SourceFileName), nil
	}
	if id == SettingsID {
		return filepath.Join(storeDir, filepath.FromSlash(harness.SettingsFileName)), nil
	}
	parts := strings.Split(id, "/")
	if len(parts) != 3 || parts[0] != "skills" {
		return "", fmt.Errorf("invalid item id: %q", id)
	}
	for _, part := range parts[1:] {
		if err := skill.ValidateName(part); err != nil {
			return "", fmt.Errorf("invalid item id: %q", id)
		}
	}
	return filepath.Join(storeDir, "skills", parts[1], parts[2]), nil
}

// ItemID returns the ID of the item that lives at path in storeDir, or false
// when path is not an item's location.
func ItemID(storeDir, path string) (string, bool) {
	rel, err := filepath.Rel(storeDir, path)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if rel == harness.SourceFileName {
		return InstructionsID, true
	}
	if _, err := ItemPath(storeDir, rel); err != nil {
		return "", false
	}
	return rel, true
}

// Hash returns the content hash of the file or directory tree at path (see
// HashFS). A symlink at path is an error.
func Hash(path string) (string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return "", fmt.Errorf("hash %s: not a regular file or directory: %s", path, path)
	}
	sum, err := HashFS(os.DirFS(filepath.Dir(path)), filepath.Base(path))
	if err != nil {
		return "", fmt.Errorf("hash %s: %w", path, err)
	}
	return sum, nil
}

// HashFS returns the content hash of the file or directory tree at root in
// fsys: SHA-256 over each entry's slash-separated path relative to root,
// kind, and bytes, in lexical order. The kind records directories, regular
// files, and whether a file is executable; other permission bits are left out
// so the umask does not change the hash. Windows does not store an executable
// bit, so there no file counts as executable and a tarball hashes the same as
// its copy on disk. Symlinks and other special files are errors.
func HashFS(fsys fs.FS, root string) (string, error) {
	sum := sha256.New()
	err := fs.WalkDir(fsys, root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := "."
		if name != root {
			rel = strings.TrimPrefix(name, root+"/")
			if root == "." {
				rel = name
			}
		}
		info, err := d.Info()
		if err != nil {
			return err
		}

		var kind string
		switch {
		case info.IsDir():
			kind = "d"
		case info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 && runtime.GOOS != "windows":
			kind = "x"
		case info.Mode().IsRegular():
			kind = "f"
		default:
			return fmt.Errorf("not a regular file or directory: %s", name)
		}
		fmt.Fprintf(sum, "%s\x00%s\x00", rel, kind)
		if kind == "d" {
			return nil
		}

		file, err := fsys.Open(name)
		if err != nil {
			return err
		}
		defer file.Close()
		fmt.Fprintf(sum, "%d\x00", info.Size())
		_, err = io.Copy(sum, file)
		return err
	})
	if err != nil {
		return "", err
	}
	return "sha256:" + hex.EncodeToString(sum.Sum(nil)), nil
}

// HasLocalEdits reports whether the installed item no longer matches the
// hash recorded when it was installed. A missing item counts as edited.
func HasLocalEdits(storeDir string, e Entry) (bool, error) {
	path, err := ItemPath(storeDir, e.ID)
	if err != nil {
		return false, err
	}
	if _, err := os.Lstat(path); errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	hash, err := Hash(path)
	if err != nil {
		return false, err
	}
	return hash != e.Hash, nil
}

// Installed is what the manifest records as installed.
type Installed struct {
	Instructions bool
	Settings     bool
	// Skills are sorted by name.
	Skills []skill.Skill
}

// LoadInstalled reads the installed items from the manifest in storeDir. An
// installed item missing from the store, or two installed skills with the
// same name, is an error: harness skill directories are flat.
func LoadInstalled(storeDir string) (Installed, error) {
	m, err := LoadManifest(storeDir)
	if err != nil {
		return Installed{}, err
	}
	var installed Installed
	ids := make(map[string]string)
	for _, e := range m.Items {
		path, err := ItemPath(storeDir, e.ID)
		if err != nil {
			return Installed{}, err
		}
		if _, err := os.Lstat(path); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return Installed{}, fmt.Errorf("installed item is missing from the store: %s", e.ID)
			}
			return Installed{}, err
		}
		if e.ID == InstructionsID {
			installed.Instructions = true
			continue
		}
		if e.ID == SettingsID {
			installed.Settings = true
			continue
		}
		name := filepath.Base(path)
		if other, ok := ids[name]; ok {
			return Installed{}, fmt.Errorf("two installed skills are named %q: %s and %s", name, other, e.ID)
		}
		ids[name] = e.ID
		installed.Skills = append(installed.Skills, skill.Skill{Name: name, SourceDir: path})
	}
	sort.Slice(installed.Skills, func(i, j int) bool { return installed.Skills[i].Name < installed.Skills[j].Name })
	return installed, nil
}

// Unusable reports why storeDir should not be used as a managed store: "a
// symlink" when it is one, "a git clone" when it holds .git, and "" when
// neither (including when it does not exist).
func Unusable(storeDir string) (string, error) {
	info, err := os.Lstat(storeDir)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		return "a symlink", nil
	}
	if _, err := os.Lstat(filepath.Join(storeDir, ".git")); err == nil {
		return "a git clone", nil
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return "", nil
}
