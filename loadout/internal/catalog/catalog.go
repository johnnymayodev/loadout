// Package catalog lists the instructions file, settings file, and skills a
// source repository offers and copies them out. A source is either a local checkout or a GitHub
// tarball held in memory; both are read through fs.FS so they give identical
// catalogs for the same tree.
package catalog

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/settings"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// Kind says whether an item is the instructions file, the settings file, or a
// skill.
type Kind string

const (
	// Instructions is the global instructions file.
	Instructions Kind = "instructions"
	// Settings is the Claude Code settings file.
	Settings Kind = "settings"
	// Skill is one skill directory.
	Skill Kind = "skill"
)

// skillsDir is the directory in a source that holds skill groups.
const skillsDir = "skills"

// Item is one installable entry in a source.
type Item struct {
	// ID is store.InstructionsID, store.SettingsID, or
	// "skills/<group>/<name>".
	ID    string
	Kind  Kind
	Group string // empty for the instructions and settings files
	Name  string
	// Hash is the item's content hash (store.HashFS).
	Hash string
	// Unavailable is why the item cannot be installed; empty when it can.
	Unavailable string
	// Meta is a skill's usage note and required skills.
	Meta skill.Meta
}

// Source is a repository tree that items are read from.
type Source struct {
	fsys fs.FS
	// Label is recorded in the store manifest: "local:<path>" or
	// "<owner>/<name>@<commit>".
	Label string
}

// LocalSource reads a checkout at root on disk.
func LocalSource(root string) (*Source, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("source %s: %w", abs, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("source is not a directory: %s", abs)
	}
	return &Source{fsys: os.DirFS(abs), Label: "local:" + abs}, nil
}

// Catalog lists the source's items: the instructions file first, then the
// settings file, then skills grouped by folder A-Z with the other group last. Skill names must be unique
// across groups because harness skill directories are flat, so every copy of
// a duplicated name is unavailable.
func (s *Source) Catalog() ([]Item, error) {
	var items []Item

	if info, err := fs.Stat(s.fsys, harness.SourceFileName); err == nil && info.Mode().IsRegular() {
		items = append(items, s.item(store.InstructionsID, Instructions, "", harness.SourceFileName, harness.SourceFileName))
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	if info, err := fs.Stat(s.fsys, harness.SettingsFileName); err == nil && info.Mode().IsRegular() {
		it := s.item(store.SettingsID, Settings, "", harness.SettingsFileName, harness.SettingsFileName)
		if it.Unavailable == "" {
			if _, err := s.Settings(); err != nil {
				it.Unavailable = err.Error()
			}
		}
		items = append(items, it)
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	groups, err := readDirIfExists(s.fsys, skillsDir)
	if err != nil {
		return nil, err
	}
	var skills []Item
	for _, group := range groups {
		if !group.IsDir() || skill.ValidateName(group.Name()) != nil {
			continue
		}
		groupDir := path.Join(skillsDir, group.Name())
		entries, err := fs.ReadDir(s.fsys, groupDir)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if !entry.IsDir() || skill.ValidateName(entry.Name()) != nil {
				continue
			}
			dir := path.Join(groupDir, entry.Name())
			info, err := fs.Stat(s.fsys, path.Join(dir, "SKILL.md"))
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			it := s.item(dir, Skill, group.Name(), entry.Name(), dir)
			it.Meta, _ = skill.ReadMeta(s.fsys, dir)
			skills = append(skills, it)
		}
	}

	markDuplicates(skills)
	items = append(items, skills...)
	SortItems(items)
	return items, nil
}

// Settings returns the values in the source's settings file.
func (s *Source) Settings() ([]settings.Value, error) {
	data, err := fs.ReadFile(s.fsys, harness.SettingsFileName)
	if err != nil {
		return nil, err
	}
	return settings.Parse(data)
}

// kindOrder is the order SortItems lists kinds in.
var kindOrder = map[Kind]int{Instructions: 0, Settings: 1, Skill: 2}

// SortItems orders items the way catalogs list them: the instructions file
// first, then the settings file, then skills by group A-Z with the catch-all other group last, then
// by name.
func SortItems(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		if a.Kind != b.Kind {
			return kindOrder[a.Kind] < kindOrder[b.Kind]
		}
		if a.Group != b.Group {
			if a.Group == "other" || b.Group == "other" {
				return b.Group == "other"
			}
			return a.Group < b.Group
		}
		return a.Name < b.Name
	})
}

// ItemFromID describes an item by its ID alone (no hash), for installed
// items the source no longer offers. ok is false for an invalid ID.
func ItemFromID(id string) (Item, bool) {
	if _, err := store.ItemPath("/", id); err != nil {
		return Item{}, false
	}
	if id == store.InstructionsID {
		return Item{ID: id, Kind: Instructions, Name: harness.SourceFileName}, true
	}
	if id == store.SettingsID {
		return Item{ID: id, Kind: Settings, Name: harness.SettingsFileName}, true
	}
	parts := strings.Split(id, "/")
	return Item{ID: id, Kind: Skill, Group: parts[1], Name: parts[2]}, true
}

// item builds an Item, hashing its content. A tree that cannot be hashed (for
// example, one holding a symlink) is listed as unavailable with the reason.
func (s *Source) item(id string, kind Kind, group, name, root string) Item {
	it := Item{ID: id, Kind: kind, Group: group, Name: name}
	hash, err := store.HashFS(s.fsys, root)
	if err != nil {
		it.Unavailable = err.Error()
	}
	it.Hash = hash
	return it
}

func markDuplicates(skills []Item) {
	groups := make(map[string][]string)
	for _, it := range skills {
		groups[it.Name] = append(groups[it.Name], it.Group)
	}
	for i, it := range skills {
		if len(groups[it.Name]) < 2 || skills[i].Unavailable != "" {
			continue
		}
		var others []string
		for _, g := range groups[it.Name] {
			if g != it.Group {
				others = append(others, path.Join(skillsDir, g))
			}
		}
		sort.Strings(others)
		skills[i].Unavailable = "skill name also used in " + strings.Join(others, ", ")
	}
}

func readDirIfExists(fsys fs.FS, name string) ([]fs.DirEntry, error) {
	entries, err := fs.ReadDir(fsys, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return entries, err
}

// Materialize copies the item to dst on disk, which must not exist yet. The
// instructions or settings file becomes the file dst; a skill becomes the
// directory dst.
// Files are created with the process umask and keep their executable bit.
func (s *Source) Materialize(it Item, dst string) error {
	if it.Unavailable != "" {
		return fmt.Errorf("%s is unavailable: %s", it.ID, it.Unavailable)
	}
	root := it.ID
	if it.Kind == Instructions {
		root = harness.SourceFileName
	}
	return fs.WalkDir(s.fsys, root, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := dst
		if name != root {
			rel := filepath.FromSlash(strings.TrimPrefix(name, root+"/"))
			// A name that is plain on one system can be a device or an
			// alternate data stream on Windows.
			if !filepath.IsLocal(rel) {
				return fmt.Errorf("file name is not allowed on this system: %s", name)
			}
			target = filepath.Join(dst, rel)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return os.Mkdir(target, 0o777)
		case info.Mode().IsRegular():
			return copyFile(s.fsys, name, target, info.Mode().Perm()&0o111 != 0)
		default:
			return fmt.Errorf("not a regular file or directory: %s", name)
		}
	})
}

func copyFile(fsys fs.FS, name, target string, executable bool) error {
	perm := os.FileMode(0o666)
	if executable {
		perm = 0o777
	}
	src, err := fsys.Open(name)
	if err != nil {
		return err
	}
	defer src.Close()
	out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, src); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
