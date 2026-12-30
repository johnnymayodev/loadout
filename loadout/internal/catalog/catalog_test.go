package catalog

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/store"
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

// writeTree builds a repository tree with instructions, two skill groups, a
// name duplicated across groups, a directory without SKILL.md, and files
// outside the catalog.
func writeTree(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "AGENTS.global.md"), "rules\n", 0o644)
	writeFile(t, filepath.Join(root, "README.md"), "readme\n", 0o644)
	writeFile(t, filepath.Join(root, "loadout", "main.go"), "package main\n", 0o644)
	writeFile(t, filepath.Join(root, "skills", "global", "why", "SKILL.md"), "# why\n", 0o644)
	writeFile(t, filepath.Join(root, "skills", "global", "why", "scripts", "run.sh"), "#!/bin/sh\n", 0o755)
	writeFile(t, filepath.Join(root, "skills", "global", "architect", "SKILL.md"), "# architect\n", 0o644)
	writeFile(t, filepath.Join(root, "skills", "global", "dup", "SKILL.md"), "# dup global\n", 0o644)
	writeFile(t, filepath.Join(root, "skills", "go", "testing", "SKILL.md"), "# testing\n", 0o644)
	writeFile(t, filepath.Join(root, "skills", "go", "dup", "SKILL.md"), "# dup go\n", 0o644)
	writeFile(t, filepath.Join(root, "skills", "go", "notes", "README.md"), "not a skill\n", 0o644)
	if err := os.MkdirAll(filepath.Join(root, "skills", "global", "why", "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	return root
}

// tarEntry is one crafted archive entry. Name is the full entry name,
// including any top-level directory.
type tarEntry struct {
	Name     string
	Type     byte
	Mode     int64
	Body     string
	Size     int64 // overrides len(Body) when non-zero; the body is zero-padded
	Linkname string
}

func buildTarball(t *testing.T, commit string, entries []tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if commit != "" {
		if err := tw.WriteHeader(&tar.Header{
			Typeflag:   tar.TypeXGlobalHeader,
			Name:       "pax_global_header",
			PAXRecords: map[string]string{"comment": commit},
			Format:     tar.FormatPAX,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range entries {
		size := int64(len(e.Body))
		if e.Size != 0 {
			size = e.Size
		}
		if e.Type != tar.TypeReg {
			size = 0
		}
		hdr := &tar.Header{Name: e.Name, Typeflag: e.Type, Mode: e.Mode, Size: size, Linkname: e.Linkname}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if size > 0 {
			body := make([]byte, size)
			copy(body, e.Body)
			if _, err := tw.Write(body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// tarballOf archives a directory tree the way GitHub does: every entry under
// one top-level directory, directories with a trailing slash.
func tarballOf(t *testing.T, root, commit string) []byte {
	t.Helper()
	const top = "owner-repo-" + "abc1234"
	entries := []tarEntry{{Name: top + "/", Type: tar.TypeDir, Mode: 0o775}}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == root {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			entries = append(entries, tarEntry{Name: top + "/" + filepath.ToSlash(rel) + "/", Type: tar.TypeDir, Mode: 0o775})
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		entries = append(entries, tarEntry{Name: top + "/" + filepath.ToSlash(rel), Type: tar.TypeReg, Mode: int64(info.Mode().Perm()), Body: string(data)})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return buildTarball(t, commit, entries)
}

// serve starts a codeload stand-in that serves body for owner/repo@main and
// 404 for anything else.
func serve(t *testing.T, body []byte) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/owner/repo/tar.gz/main" {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func fetch(t *testing.T, body []byte) (*Source, error) {
	t.Helper()
	return FetchTarball(context.Background(), http.DefaultClient, serve(t, body), Repo{Owner: "owner", Name: "repo", Ref: "main"})
}

func mustCatalog(t *testing.T, src *Source) []Item {
	t.Helper()
	items, err := src.Catalog()
	if err != nil {
		t.Fatalf("Catalog: %v", err)
	}
	return items
}

func TestParseRepo(t *testing.T) {
	valid := map[string]Repo{
		"johnnymayodev/loadout":            {"johnnymayodev", "loadout", "main"},
		"someone/fork@dev":                 {"someone", "fork", "dev"},
		"some.one/my_fork-2@feature/x":     {"some.one", "my_fork-2", "feature/x"},
		"o/r@0123456789abcdef0123456789ab": {"o", "r", "0123456789abcdef0123456789ab"},
	}
	for in, want := range valid {
		if got, err := ParseRepo(in); err != nil || got != want {
			t.Errorf("ParseRepo(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "agents", "/agents", "owner/", "a/b/c", "../x", "o/r@", "o/r@../x", "o/r@a b", "o/r@/x", "o/r@x/", "o/r@a?b", "o/..@main"} {
		if _, err := ParseRepo(in); err == nil {
			t.Errorf("ParseRepo(%q) unexpectedly succeeded", in)
		}
	}
	if got := (Repo{"o", "r", "main"}).String(); got != "o/r@main" {
		t.Errorf("String = %q", got)
	}
}

func TestLocalCatalog(t *testing.T) {
	root := writeTree(t)
	src, err := LocalSource(root)
	if err != nil {
		t.Fatalf("LocalSource: %v", err)
	}
	if src.Label != "local:"+root {
		t.Errorf("Label = %q", src.Label)
	}

	var ids []string
	unavailable := map[string]string{}
	for _, it := range mustCatalog(t, src) {
		ids = append(ids, it.ID)
		if it.Unavailable != "" {
			unavailable[it.ID] = it.Unavailable
		}
		if !strings.HasPrefix(it.Hash, "sha256:") {
			t.Errorf("%s hash = %q", it.ID, it.Hash)
		}
	}
	want := []string{
		"instructions",
		"skills/global/architect",
		"skills/global/dup",
		"skills/global/why",
		"skills/go/dup",
		"skills/go/testing",
	}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("catalog ids = %v, want %v", ids, want)
	}
	wantUnavailable := map[string]string{
		"skills/global/dup": "skill name also used in skills/go",
		"skills/go/dup":     "skill name also used in skills/global",
	}
	if !reflect.DeepEqual(unavailable, wantUnavailable) {
		t.Errorf("unavailable = %v, want %v", unavailable, wantUnavailable)
	}

	why, _ := store.Hash(filepath.Join(root, "skills", "global", "why"))
	for _, it := range mustCatalog(t, src) {
		if it.ID == "skills/global/why" && it.Hash != why {
			t.Errorf("why hash = %s, want store.Hash %s", it.Hash, why)
		}
	}
}

func TestLocalCatalogMarksSymlinkedContentUnavailable(t *testing.T) {
	root := writeTree(t)
	testenv.Symlink(t, "/etc/passwd", filepath.Join(root, "skills", "global", "why", "link"))
	src, err := LocalSource(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range mustCatalog(t, src) {
		if it.ID == "skills/global/why" && !strings.Contains(it.Unavailable, "not a regular file or directory") {
			t.Errorf("why Unavailable = %q", it.Unavailable)
		}
	}
}

func TestLocalCatalogEmptyTree(t *testing.T) {
	src, err := LocalSource(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if items := mustCatalog(t, src); len(items) != 0 {
		t.Errorf("Catalog = %+v, want empty", items)
	}
	if _, err := LocalSource(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("LocalSource of a missing directory unexpectedly succeeded")
	}
}

func TestLocalCatalogOfThisRepository(t *testing.T) {
	src, err := LocalSource(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	items := mustCatalog(t, src)
	if len(items) < 3 || items[0].ID != "instructions" || items[1].ID != "settings/claude.json" || items[2].Kind != Skill {
		t.Fatalf("catalog of the repository = %+v", items)
	}
	names := make(map[string]bool)
	for _, it := range items {
		names[it.Name] = true
	}
	for _, it := range items {
		if it.Unavailable != "" {
			t.Errorf("%s is unavailable: %s", it.ID, it.Unavailable)
		}
		if it.Kind != Skill {
			continue
		}
		if it.Meta.Usage == "" {
			t.Errorf("%s has no metadata.usage", it.ID)
		}
		for _, req := range it.Meta.Requires {
			if !names[req] {
				t.Errorf("%s requires %s, which is not in the catalog", it.ID, req)
			}
		}
	}
}

func TestTarballMatchesLocal(t *testing.T) {
	root := writeTree(t)
	local, err := LocalSource(root)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := fetch(t, tarballOf(t, root, "deadbeef"))
	if err != nil {
		t.Fatalf("FetchTarball: %v", err)
	}
	if remote.Label != "owner/repo@deadbeef" {
		t.Errorf("Label = %q", remote.Label)
	}
	if got, want := mustCatalog(t, remote), mustCatalog(t, local); !reflect.DeepEqual(got, want) {
		t.Errorf("tarball catalog differs from local:\n got %+v\nwant %+v", got, want)
	}
	if _, err := fs.Stat(remote.fsys, "README.md"); err == nil {
		t.Error("tarball kept a file outside the catalog")
	}
}

func TestSettingsItem(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "settings", "claude.json"), `{"attribution": {"pr": ""}}`, 0o644)
	writeFile(t, filepath.Join(root, "settings", "other.json"), `{}`, 0o644)
	local, err := LocalSource(root)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := fetch(t, tarballOf(t, root, "c0ffee"))
	if err != nil {
		t.Fatal(err)
	}
	for name, src := range map[string]*Source{"local": local, "tarball": remote} {
		items := mustCatalog(t, src)
		if len(items) != 1 || items[0].Kind != Settings || items[0].Unavailable != "" {
			t.Fatalf("%s: catalog = %+v, want the settings file", name, items)
		}
		if it, ok := ItemFromID(items[0].ID); !ok || it.Kind != Settings || it.Name != items[0].Name {
			t.Errorf("%s: ItemFromID = %+v, %v", name, it, ok)
		}
		dst := filepath.Join(t.TempDir(), "out.json")
		if err := src.Materialize(items[0], dst); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(dst); string(got) != `{"attribution": {"pr": ""}}` {
			t.Errorf("%s: materialized %s", name, got)
		}
	}

	writeFile(t, filepath.Join(root, "settings", "claude.json"), `[]`, 0o644)
	if items := mustCatalog(t, local); items[0].Unavailable == "" {
		t.Error("settings that are not an object are available")
	}
}

func TestTarballWithoutCommitUsesRef(t *testing.T) {
	remote, err := fetch(t, tarballOf(t, writeTree(t), ""))
	if err != nil {
		t.Fatal(err)
	}
	if remote.Label != "owner/repo@main" {
		t.Errorf("Label = %q", remote.Label)
	}
}

func TestFetchTarballHTTPErrors(t *testing.T) {
	url := serve(t, nil)
	_, err := FetchTarball(context.Background(), http.DefaultClient, url, Repo{Owner: "owner", Name: "missing", Ref: "main"})
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Errorf("missing repo error = %v", err)
	}
	if _, err := fetch(t, []byte("not gzip")); err == nil {
		t.Error("non-gzip body unexpectedly succeeded")
	}
}

func TestTarballRejectsHostileArchives(t *testing.T) {
	const top = "owner-repo-abc/"
	skill := tarEntry{Name: top + "skills/global/why/SKILL.md", Type: tar.TypeReg, Mode: 0o644, Body: "# why\n"}
	cases := map[string]struct {
		entries []tarEntry
		wantErr string
	}{
		"parent traversal": {
			[]tarEntry{skill, {Name: top + "../../etc/passwd", Type: tar.TypeReg, Body: "x"}},
			"unsafe archive entry name",
		},
		"inner traversal": {
			[]tarEntry{{Name: top + "skills/../../x", Type: tar.TypeReg, Body: "x"}},
			"unsafe archive entry name",
		},
		"absolute path": {
			[]tarEntry{{Name: "/etc/passwd", Type: tar.TypeReg, Body: "x"}},
			"unsafe archive entry name",
		},
		"backslash": {
			[]tarEntry{{Name: top + `skills\..\x`, Type: tar.TypeReg, Body: "x"}},
			"unsafe archive entry name",
		},
		"second top-level directory": {
			[]tarEntry{skill, {Name: "other/skills/global/x/SKILL.md", Type: tar.TypeReg, Body: "x"}},
			"outside the top-level directory",
		},
		"symlink in skills": {
			[]tarEntry{skill, {Name: top + "skills/global/why/link", Type: tar.TypeSymlink, Linkname: "/etc/passwd"}},
			"unsupported archive entry",
		},
		"hard link in skills": {
			[]tarEntry{skill, {Name: top + "skills/global/why/link", Type: tar.TypeLink, Linkname: top + "README.md"}},
			"unsupported archive entry",
		},
		"symlink instructions": {
			[]tarEntry{{Name: top + "AGENTS.global.md", Type: tar.TypeSymlink, Linkname: "/etc/passwd"}},
			"unsupported archive entry",
		},
		"oversized file": {
			[]tarEntry{{Name: top + "skills/global/why/big.bin", Type: tar.TypeReg, Size: 2048}},
			"archive entry is larger than 1024 bytes",
		},
		"oversized catalog": {
			[]tarEntry{
				{Name: top + "skills/global/a/big.bin", Type: tar.TypeReg, Size: 1000},
				{Name: top + "skills/global/b/big.bin", Type: tar.TypeReg, Size: 1000},
				{Name: top + "skills/global/c/big.bin", Type: tar.TypeReg, Size: 1000},
			},
			"skills and instructions are larger than 2048 bytes",
		},
		"oversized archive": {
			[]tarEntry{skill, {Name: top + "assets/huge.bin", Type: tar.TypeReg, Size: 32768}},
			"archive is larger than 16384 bytes",
		},
	}

	lowerLimits(t, 16384, 2048, 1024)
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := fetch(t, buildTarball(t, "abc", tc.entries))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("FetchTarball error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestTarballIgnoresLinksOutsideCatalog(t *testing.T) {
	const top = "owner-repo-abc/"
	src, err := fetch(t, buildTarball(t, "abc", []tarEntry{
		{Name: top, Type: tar.TypeDir, Mode: 0o755},
		{Name: top + "docs/link", Type: tar.TypeSymlink, Linkname: "/etc/passwd"},
		{Name: top + "skills/global/why/SKILL.md", Type: tar.TypeReg, Mode: 0o644, Body: "# why\n"},
	}))
	if err != nil {
		t.Fatalf("FetchTarball: %v", err)
	}
	if items := mustCatalog(t, src); len(items) != 1 || items[0].ID != "skills/global/why" {
		t.Errorf("Catalog = %+v", items)
	}
}

func lowerLimits(t *testing.T, archive, kept, file int64) {
	t.Helper()
	oldArchive, oldKept, oldFile := maxArchiveBytes, maxKeptBytes, maxFileBytes
	maxArchiveBytes, maxKeptBytes, maxFileBytes = archive, kept, file
	t.Cleanup(func() { maxArchiveBytes, maxKeptBytes, maxFileBytes = oldArchive, oldKept, oldFile })
}

func TestMaterialize(t *testing.T) {
	root := writeTree(t)
	local, err := LocalSource(root)
	if err != nil {
		t.Fatal(err)
	}
	remote, err := fetch(t, tarballOf(t, root, "deadbeef"))
	if err != nil {
		t.Fatal(err)
	}

	for name, src := range map[string]*Source{"local": local, "tarball": remote} {
		t.Run(name, func(t *testing.T) {
			dst := t.TempDir()
			for _, it := range mustCatalog(t, src) {
				if it.Unavailable != "" {
					if err := src.Materialize(it, filepath.Join(dst, "unavailable")); err == nil {
						t.Errorf("Materialize(%s) of an unavailable item succeeded", it.ID)
					}
					continue
				}
				target := filepath.Join(dst, it.Name)
				if err := src.Materialize(it, target); err != nil {
					t.Fatalf("Materialize(%s): %v", it.ID, err)
				}
				if hash, err := store.Hash(target); err != nil || hash != it.Hash {
					t.Errorf("%s materialized hash = %s, %v; want %s", it.ID, hash, err, it.Hash)
				}
				if err := src.Materialize(it, target); err == nil {
					t.Errorf("Materialize(%s) over an existing path succeeded", it.ID)
				}
			}
			info, err := os.Stat(filepath.Join(dst, "why", "scripts", "run.sh"))
			if err != nil || (info.Mode().Perm()&0o100 == 0 && runtime.GOOS != "windows") {
				t.Errorf("run.sh lost its executable bit: %v, %v", info, err)
			}
			if data, err := os.ReadFile(filepath.Join(dst, "AGENTS.global.md")); err != nil || string(data) != "rules\n" {
				t.Errorf("instructions = %q, %v", data, err)
			}
		})
	}
}

func TestItemFromIDAndSort(t *testing.T) {
	var items []Item
	for _, id := range []string{"skills/go/b", "skills/other/x", "skills/alpha/z", "skills/global/y", "instructions", "skills/go/a"} {
		it, ok := ItemFromID(id)
		if !ok {
			t.Fatalf("ItemFromID(%q) failed", id)
		}
		items = append(items, it)
	}
	if items[4].Name != "AGENTS.global.md" || items[4].Kind != Instructions || items[0].Group != "go" || items[0].Name != "b" {
		t.Errorf("items = %+v", items)
	}
	SortItems(items)
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	want := []string{"instructions", "skills/alpha/z", "skills/global/y", "skills/go/a", "skills/go/b", "skills/other/x"}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("sorted = %v, want %v", ids, want)
	}
	if _, ok := ItemFromID("skills/../x"); ok {
		t.Error("ItemFromID accepted an invalid id")
	}
}
