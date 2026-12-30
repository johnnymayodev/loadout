package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/settings"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

func writeFile(t *testing.T, path, contents string, perm os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), perm); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, perm); err != nil {
		t.Fatal(err)
	}
}

func writeSkill(t *testing.T, dir string) {
	t.Helper()
	writeFile(t, filepath.Join(dir, "SKILL.md"), "# skill\n", 0o644)
	writeFile(t, filepath.Join(dir, "scripts", "run.sh"), "#!/bin/sh\n", 0o755)
}

func mustHash(t *testing.T, path string) string {
	t.Helper()
	hash, err := Hash(path)
	if err != nil {
		t.Fatalf("Hash(%s): %v", path, err)
	}
	return hash
}

func TestManifestRoundTrip(t *testing.T) {
	dir := t.TempDir()

	empty, err := LoadManifest(dir)
	if err != nil || len(empty.Items) != 0 {
		t.Fatalf("LoadManifest on an empty store = %+v, %v", empty, err)
	}

	want := Manifest{Items: []Entry{
		{ID: InstructionsID, Source: "johnnymayodev/loadout@abc123", Hash: "sha256:00"},
		{ID: "skills/global/why", Source: "local:/src/agents", Hash: "sha256:11"},
	}}
	if err := SaveManifest(dir, want); err != nil {
		t.Fatalf("SaveManifest: %v", err)
	}
	got, err := LoadManifest(dir)
	if err != nil {
		t.Fatalf("LoadManifest: %v", err)
	}
	if len(got.Items) != 2 || got.Items[0] != want.Items[0] || got.Items[1] != want.Items[1] {
		t.Fatalf("LoadManifest = %+v, want %+v", got, want)
	}
	if e, ok := got.Find("skills/global/why"); !ok || e.Source != "local:/src/agents" {
		t.Errorf("Find = %+v, %v", e, ok)
	}
	if _, ok := got.Find("skills/global/missing"); ok {
		t.Error("Find found a missing item")
	}
}

func TestManifestCopies(t *testing.T) {
	dir := t.TempDir()
	m := Manifest{Items: []Entry{{ID: InstructionsID, Hash: "sha256:00"}}}
	m = m.WithCopy(Copy{Target: testenv.Path("/h/.gemini/AGENTS.md"), ID: InstructionsID, Hash: "sha256:01"})
	m = m.WithCopy(Copy{Target: testenv.Path("/h/.gemini/config/skills/why"), ID: "skills/global/why", Hash: "sha256:02"})
	m = m.WithCopy(Copy{Target: testenv.Path("/h/.gemini/AGENTS.md"), ID: InstructionsID, Hash: "sha256:03"})
	if err := SaveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	got, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Copies) != 2 {
		t.Fatalf("copies = %+v, want 2 (a repeated target replaces its record)", got.Copies)
	}
	if c, ok := got.FindCopy(testenv.Path("/h/.gemini/AGENTS.md")); !ok || c.Hash != "sha256:03" {
		t.Errorf("FindCopy = %+v, %v", c, ok)
	}
	if copies := got.CopiesOf("skills/global/why"); len(copies) != 1 {
		t.Errorf("CopiesOf = %+v", copies)
	}
	// Dropping an item keeps the copies; they are removed one by one.
	if next := got.WithoutItem(InstructionsID); len(next.Items) != 0 || len(next.Copies) != 2 {
		t.Errorf("WithoutItem = %+v", next)
	}
	if next := got.WithoutCopy(testenv.Path("/h/.gemini/AGENTS.md")); len(next.Copies) != 1 {
		t.Errorf("WithoutCopy = %+v", next.Copies)
	}
}

func TestManifestMerges(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "settings.json")
	value := settings.Value{Path: []string{"attribution", "pr"}, Value: json.RawMessage(`""`)}
	m := Manifest{Items: []Entry{{ID: SettingsID, Source: "s", Hash: "h"}}}.WithMerge(Merge{Target: target, Values: []settings.Value{value}})
	// Changes to other records must not drop it.
	m = m.WithCopy(Copy{Target: filepath.Join(dir, "c"), ID: InstructionsID, Hash: "h"}).WithoutCopy(filepath.Join(dir, "c")).WithoutItem(SettingsID)
	if err := SaveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
	got, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := got.FindMerge(target); !ok || !settings.SameValues(r.Values, []settings.Value{value}) {
		t.Errorf("FindMerge = %+v, %v", r, ok)
	}
	if left := got.WithoutMerge(target); len(left.Merges) != 0 {
		t.Errorf("WithoutMerge left %+v", left.Merges)
	}

	for _, body := range []string{
		`{"items": [], "merges": [{"target": "relative", "values": []}]}`,
		`{"items": [], "merges": [{"target": ` + strconv.Quote(target) + `, "values": [{"path": [], "value": 1}]}]}`,
	} {
		writeFile(t, filepath.Join(dir, ManifestName), body, 0o644)
		if _, err := LoadManifest(dir); err == nil {
			t.Errorf("LoadManifest accepted %s", body)
		}
	}
}

func TestItemID(t *testing.T) {
	dir := testenv.Path("/store")
	cases := map[string]struct {
		id string
		ok bool
	}{
		testenv.Path("/store/AGENTS.global.md"):         {InstructionsID, true},
		testenv.Path("/store/skills/global/why"):        {"skills/global/why", true},
		testenv.Path("/store/skills/global"):            {"", false},
		testenv.Path("/elsewhere/skills/global/why"):    {"", false},
		testenv.Path("/store/skills/global/why/nested"): {"", false},
	}
	for path, want := range cases {
		id, ok := ItemID(dir, path)
		if id != want.id || ok != want.ok {
			t.Errorf("ItemID(%q) = %q, %v; want %q, %v", path, id, ok, want.id, want.ok)
		}
	}
}

func TestLoadManifestRejectsInvalidFiles(t *testing.T) {
	target := strconv.Quote(testenv.Path("/h/a"))
	cases := map[string]struct {
		contents string
		wantErr  string
	}{
		"malformed":     {`{"items":`, "parse store manifest"},
		"unknown field": {`{"entries": []}`, "unknown field"},
		"escaping id":   {`{"items":[{"id":"skills/../../etc","source":"x","hash":"y"}]}`, `invalid item id: "skills/../../etc"`},
		"bad prefix":    {`{"items":[{"id":"other/global/why","source":"x","hash":"y"}]}`, `invalid item id: "other/global/why"`},
		"duplicate":     {`{"items":[{"id":"instructions"},{"id":"instructions"}]}`, `duplicate item "instructions"`},
		"relative copy": {`{"items":[],"copies":[{"target":"rel/AGENTS.md","id":"instructions","hash":"y"}]}`, "copy target must be a clean absolute path"},
		"bad copy id":   {`{"items":[],"copies":[{"target":` + target + `,"id":"skills/../x","hash":"y"}]}`, `invalid item id: "skills/../x"`},
		"repeat copy":   {`{"items":[],"copies":[{"target":` + target + `,"id":"instructions"},{"target":` + target + `,"id":"instructions"}]}`, `duplicate copy ` + target},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			writeFile(t, filepath.Join(dir, ManifestName), tc.contents, 0o644)
			_, err := LoadManifest(dir)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("LoadManifest error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestItemPath(t *testing.T) {
	cases := map[string]string{
		InstructionsID:      testenv.Path("/store/AGENTS.global.md"),
		"skills/global/why": testenv.Path("/store/skills/global/why"),
		"skills/go/testing": testenv.Path("/store/skills/go/testing"),
	}
	for id, want := range cases {
		if got, err := ItemPath(testenv.Path("/store"), id); err != nil || got != want {
			t.Errorf("ItemPath(%q) = %q, %v; want %q", id, got, err, want)
		}
	}
	for _, id := range []string{"", "skills", "skills/global", "skills/global/why/extra", "skills/./why", "skills/global/..", "/skills/global/why"} {
		if _, err := ItemPath(testenv.Path("/store"), id); err == nil {
			t.Errorf("ItemPath(%q) unexpectedly succeeded", id)
		}
	}
}

func TestHash(t *testing.T) {
	a := filepath.Join(t.TempDir(), "a")
	b := filepath.Join(t.TempDir(), "b")
	writeSkill(t, a)
	writeSkill(t, b)

	base := mustHash(t, a)
	if !strings.HasPrefix(base, "sha256:") {
		t.Fatalf("Hash = %q, want a sha256: prefix", base)
	}
	if got := mustHash(t, b); got != base {
		t.Fatalf("identical trees hash differently: %s vs %s", got, base)
	}

	t.Run("ignores non-executable permission bits", func(t *testing.T) {
		if err := os.Chmod(filepath.Join(b, "SKILL.md"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := mustHash(t, b); got != base {
			t.Errorf("hash changed with a read/write permission change")
		}
	})

	changes := map[string]func(t *testing.T, dir string){
		"content": func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, "SKILL.md"), "# edited\n", 0o644)
		},
		"executable bit": func(t *testing.T, dir string) {
			if err := os.Chmod(filepath.Join(dir, "scripts", "run.sh"), 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"added file": func(t *testing.T, dir string) {
			writeFile(t, filepath.Join(dir, "notes.md"), "", 0o644)
		},
		"empty directory": func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, "assets"), 0o755); err != nil {
				t.Fatal(err)
			}
		},
		"renamed file": func(t *testing.T, dir string) {
			if err := os.Rename(filepath.Join(dir, "scripts", "run.sh"), filepath.Join(dir, "scripts", "run2.sh")); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			if name == "executable bit" && runtime.GOOS == "windows" {
				t.Skip("Windows has no executable bit")
			}
			dir := filepath.Join(t.TempDir(), "skill")
			writeSkill(t, dir)
			change(t, dir)
			if mustHash(t, dir) == base {
				t.Errorf("hash did not change")
			}
		})
	}

	t.Run("single file", func(t *testing.T) {
		file := filepath.Join(t.TempDir(), "AGENTS.global.md")
		writeFile(t, file, "rules\n", 0o644)
		before := mustHash(t, file)
		writeFile(t, file, "rules!\n", 0o644)
		if mustHash(t, file) == before {
			t.Errorf("file hash did not change with its content")
		}
	})

	t.Run("rejects symlinks", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "skill")
		writeSkill(t, dir)
		testenv.Symlink(t, testenv.Path("/etc/passwd"), filepath.Join(dir, "link"))
		if _, err := Hash(dir); err == nil || !strings.Contains(err.Error(), "not a regular file or directory") {
			t.Errorf("Hash error = %v", err)
		}
	})

	t.Run("rejects a symlinked root", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "link")
		testenv.Symlink(t, a, link)
		if _, err := Hash(link); err == nil || !strings.Contains(err.Error(), "not a regular file or directory") {
			t.Errorf("Hash error = %v", err)
		}
	})

	t.Run("missing path", func(t *testing.T) {
		if _, err := Hash(filepath.Join(t.TempDir(), "missing")); err == nil {
			t.Error("Hash of a missing path unexpectedly succeeded")
		}
	})
}

func TestHasLocalEdits(t *testing.T) {
	storeDir := t.TempDir()
	skillDir := filepath.Join(storeDir, "skills", "global", "why")
	writeSkill(t, skillDir)
	writeFile(t, filepath.Join(storeDir, "AGENTS.global.md"), "rules\n", 0o644)

	skillEntry := Entry{ID: "skills/global/why", Hash: mustHash(t, skillDir)}
	instructionsEntry := Entry{ID: InstructionsID, Hash: mustHash(t, filepath.Join(storeDir, "AGENTS.global.md"))}

	for _, e := range []Entry{skillEntry, instructionsEntry} {
		if edited, err := HasLocalEdits(storeDir, e); err != nil || edited {
			t.Errorf("HasLocalEdits(%s) on a clean item = %v, %v", e.ID, edited, err)
		}
	}

	writeFile(t, filepath.Join(skillDir, "SKILL.md"), "# edited\n", 0o644)
	if edited, err := HasLocalEdits(storeDir, skillEntry); err != nil || !edited {
		t.Errorf("HasLocalEdits after an edit = %v, %v; want true", edited, err)
	}

	if err := os.Remove(filepath.Join(storeDir, "AGENTS.global.md")); err != nil {
		t.Fatal(err)
	}
	if edited, err := HasLocalEdits(storeDir, instructionsEntry); err != nil || !edited {
		t.Errorf("HasLocalEdits on a missing item = %v, %v; want true", edited, err)
	}
}

func install(t *testing.T, dir string, ids ...string) {
	t.Helper()
	m, err := LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		path, err := ItemPath(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		if id == InstructionsID {
			writeFile(t, path, "# instructions\n", 0o644)
		} else {
			writeSkill(t, path)
		}
		m.Items = append(m.Items, Entry{ID: id, Source: "local:/src", Hash: mustHash(t, path)})
	}
	if err := SaveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
}

func TestLoadInstalled(t *testing.T) {
	dir := t.TempDir()
	install(t, dir, "skills/go/zeta", InstructionsID, "skills/global/alpha")
	// A hand-made skill is not installed.
	writeSkill(t, filepath.Join(dir, "skills", "global", "manual"))

	got, err := LoadInstalled(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !got.Instructions {
		t.Error("Instructions = false, want true")
	}
	var names []string
	for _, s := range got.Skills {
		names = append(names, s.Name+"="+s.SourceDir)
	}
	want := []string{
		"alpha=" + filepath.Join(dir, "skills", "global", "alpha"),
		"zeta=" + filepath.Join(dir, "skills", "go", "zeta"),
	}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Errorf("Skills = %v, want %v", names, want)
	}
}

func TestLoadInstalledEmpty(t *testing.T) {
	got, err := LoadInstalled(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got.Instructions || len(got.Skills) != 0 {
		t.Errorf("LoadInstalled = %+v, want nothing", got)
	}
}

func TestLoadInstalledMissingItem(t *testing.T) {
	dir := t.TempDir()
	install(t, dir, "skills/go/gone")
	if err := os.RemoveAll(filepath.Join(dir, "skills", "go", "gone")); err != nil {
		t.Fatal(err)
	}
	_, err := LoadInstalled(dir)
	if err == nil || !strings.Contains(err.Error(), "installed item is missing from the store: skills/go/gone") {
		t.Errorf("err = %v, want a missing-item error", err)
	}
}

func TestLoadInstalledDuplicateName(t *testing.T) {
	dir := t.TempDir()
	install(t, dir, "skills/global/dup", "skills/go/dup")
	_, err := LoadInstalled(dir)
	if err == nil || !strings.Contains(err.Error(), `two installed skills are named "dup": skills/global/dup and skills/go/dup`) {
		t.Errorf("err = %v, want a duplicate-name error", err)
	}
}

func TestUnusable(t *testing.T) {
	root := t.TempDir()
	plain := filepath.Join(root, "plain")
	writeFile(t, filepath.Join(plain, ManifestName), `{"items":[]}`, 0o644)
	clone := filepath.Join(root, "clone")
	if err := os.MkdirAll(filepath.Join(clone, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	testenv.Symlink(t, clone, link)

	for _, tc := range []struct{ dir, want string }{
		{filepath.Join(root, "missing"), ""},
		{plain, ""},
		{clone, "a git clone"},
		{link, "a symlink"},
	} {
		got, err := Unusable(tc.dir)
		if err != nil {
			t.Fatalf("Unusable(%s): %v", tc.dir, err)
		}
		if got != tc.want {
			t.Errorf("Unusable(%s) = %q, want %q", filepath.Base(tc.dir), got, tc.want)
		}
	}
}
