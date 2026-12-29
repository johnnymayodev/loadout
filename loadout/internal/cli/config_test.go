package cli_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/cli"
	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

func runList(t *testing.T, home string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.RunWith(args, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	return code, stdout.String(), stderr.String()
}

func TestConfiguredStoreIsUsed(t *testing.T) {
	home := t.TempDir()
	store := filepath.Join(t.TempDir(), "store")
	if err := config.Save(config.Path(filepath.Join(home, ".config")), config.Config{Store: store}); err != nil {
		t.Fatal(err)
	}
	mustMkdirAll(t, filepath.Join(store, "skills", "global", "git-release"))
	mustWriteFile(t, filepath.Join(store, "skills", "global", "git-release", "SKILL.md"), "# git-release\n")
	installIn(t, store, "skills/global/git-release")
	mustMkdirAll(t, filepath.Join(home, ".claude", "skills"))
	mustSymlink(t, filepath.Join(store, "skills", "global", "git-release"), filepath.Join(home, ".claude", "skills", "git-release"))

	code, stdout, stderr := runList(t, home, "skills", "--list")
	if code != 0 {
		t.Fatalf("exit code = %d; stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "Skills in "+store) {
		t.Errorf("stdout does not name the configured store:\n%s", stdout)
	}
	if !strings.Contains(stdout, "git-release") || !strings.Contains(stdout, "managed") {
		t.Errorf("stdout does not show the managed link into the configured store:\n%s", stdout)
	}
}

func TestInvalidConfigFails(t *testing.T) {
	home := t.TempDir()
	path := config.Path(filepath.Join(home, ".config"))
	mustMkdirAll(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(`{"store": "relative"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	code, _, stderr := runList(t, home, "--list")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "store must be an absolute path: relative") {
		t.Errorf("stderr = %q", stderr)
	}
}

// notFoundServer stands in for codeload and answers every request with 404,
// so golden scenarios never touch the network.
func notFoundServer(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	return srv.URL
}

func mustHash(t *testing.T, path string) string {
	t.Helper()
	hash, err := store.Hash(path)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

// catalogFixture builds a checkout at ~/src and a store that covers every
// catalog row state: installed and current, installed with an upstream
// change and local edits, installed but gone from the source, present but
// unmanaged, not installed, and unavailable (a name in two groups).
func catalogFixture(t *testing.T, home string) {
	t.Helper()
	src := filepath.Join(home, "src")
	mustMkdirAll(t, filepath.Join(src, "skills", "global", "architect"))
	mustWriteFile(t, filepath.Join(src, "AGENTS.global.md"), "rules\n")
	mustWriteFile(t, filepath.Join(src, "skills", "global", "architect", "SKILL.md"), "# architect\n")
	for _, dir := range []string{"global/why", "global/council", "global/dup", "go/dup"} {
		mustMkdirAll(t, filepath.Join(src, "skills", dir))
		mustWriteFile(t, filepath.Join(src, "skills", dir, "SKILL.md"), "# "+dir+"\n")
	}

	storeDir := filepath.Join(home, harness.SourceDirName)
	mustMkdirAll(t, filepath.Join(storeDir, "skills", "global", "why"))
	mustMkdirAll(t, filepath.Join(storeDir, "skills", "global", "old-skill"))
	mustMkdirAll(t, filepath.Join(storeDir, "skills", "global", "council"))
	mustWriteFile(t, filepath.Join(storeDir, "AGENTS.global.md"), "rules\n")
	mustWriteFile(t, filepath.Join(storeDir, "skills", "global", "why", "SKILL.md"), "# my edit\n")
	mustWriteFile(t, filepath.Join(storeDir, "skills", "global", "old-skill", "SKILL.md"), "# old\n")
	mustWriteFile(t, filepath.Join(storeDir, "skills", "global", "council", "SKILL.md"), "# hand-made\n")
	err := store.SaveManifest(storeDir, store.Manifest{Items: []store.Entry{
		{ID: "instructions", Source: "local:" + src, Hash: mustHash(t, filepath.Join(storeDir, "AGENTS.global.md"))},
		{ID: "skills/global/why", Source: "local:" + src, Hash: "sha256:old"},
		{ID: "skills/global/old-skill", Source: "local:" + src, Hash: mustHash(t, filepath.Join(storeDir, "skills", "global", "old-skill"))},
	}})
	if err != nil {
		t.Fatal(err)
	}
}

func emptyCheckout(t *testing.T, home string) {
	t.Helper()
	mustMkdirAll(t, filepath.Join(home, "src", "skills"))
}

func emptyDir(t *testing.T, home string) {
	t.Helper()
	mustMkdirAll(t, filepath.Join(home, "empty"))
}

// tarballServer serves a one-skill GitHub-style tarball for owner/name@ref
// at commit abc123 and 404 for anything else.
func tarballServer(t *testing.T, owner, name, ref string) string {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	entries := []struct{ name, body string }{
		{"AGENTS.global.md", "rules\n"},
		{"skills/global/why/SKILL.md", "# why\n"},
	}
	if err := tw.WriteHeader(&tar.Header{Typeflag: tar.TypeXGlobalHeader, Name: "pax_global_header", PAXRecords: map[string]string{"comment": "abc123"}, Format: tar.FormatPAX}); err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name + "-abc123/" + e.name, Typeflag: tar.TypeReg, Mode: 0o644, Size: int64(len(e.body))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write([]byte(e.body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	body := buf.Bytes()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/"+owner+"/"+name+"/tar.gz/"+ref {
			http.NotFound(w, r)
			return
		}
		w.Write(body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func runCatalog(t *testing.T, home, codeload string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.RunWith(args, cli.Options{
		LookupEnv:   lookupEnv(scenarioEnv(home)),
		Cwd:         home,
		Stdin:       strings.NewReader(""),
		Stdout:      &stdout,
		Stderr:      &stderr,
		CodeloadURL: codeload,
	})
	return code, stdout.String(), stderr.String()
}

func TestCatalogListDownloadsRepo(t *testing.T) {
	t.Run("--repo", func(t *testing.T) {
		home := t.TempDir()
		code, stdout, stderr := runCatalog(t, home, tarballServer(t, "someone", "fork", "dev"), "catalog", "--list", "--repo", "someone/fork@dev")
		if code != 0 {
			t.Fatalf("exit code = %d; stderr:\n%s", code, stderr)
		}
		if !strings.HasPrefix(stdout, "Catalog: someone/fork@abc123\n") || !strings.Contains(stdout, "│ why ") {
			t.Errorf("stdout:\n%s", stdout)
		}
	})

	t.Run("configured repo", func(t *testing.T) {
		home := t.TempDir()
		if err := config.Save(config.Path(filepath.Join(home, ".config")), config.Config{Repo: "me/mine@trunk"}); err != nil {
			t.Fatal(err)
		}
		code, stdout, stderr := runCatalog(t, home, tarballServer(t, "me", "mine", "trunk"), "catalog", "--list")
		if code != 0 || !strings.HasPrefix(stdout, "Catalog: me/mine@abc123\n") {
			t.Errorf("exit %d, stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
		}
	})

	t.Run("--source wins over --repo", func(t *testing.T) {
		home := t.TempDir()
		emptyCheckout(t, home)
		code, stdout, _ := runCatalog(t, home, notFoundServer(t), "catalog", "--list", "--repo", "a/b", "--source", "src")
		if code != 0 || stdout != "No items in local:"+filepath.Join(home, "src")+".\n" {
			t.Errorf("exit %d, stdout:\n%s", code, stdout)
		}
	})
}

func TestCatalogListEmptySourceMarksInstalledItems(t *testing.T) {
	home := t.TempDir()
	emptyCheckout(t, home)
	storeDir := filepath.Join(home, harness.SourceDirName)
	mustMkdirAll(t, storeDir)
	mustWriteFile(t, filepath.Join(storeDir, "AGENTS.global.md"), "rules\n")
	err := store.SaveManifest(storeDir, store.Manifest{Items: []store.Entry{
		{ID: "instructions", Source: "local:x", Hash: mustHash(t, filepath.Join(storeDir, "AGENTS.global.md"))},
	}})
	if err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runCatalog(t, home, notFoundServer(t), "catalog", "--list", "--source", "src")
	if code != 0 || !strings.Contains(stdout, "not in source") {
		t.Errorf("exit %d, stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
}

func TestCopyOverrideFromConfig(t *testing.T) {
	home := t.TempDir()
	sourceAndAllLinked(t, home)
	path := config.Path(filepath.Join(home, ".config"))

	// By default Antigravity copies, so its symlink would be out of sync.
	modes := linkModes(home)
	if modes == nil {
		modes = map[string]bool{}
	}
	modes["antigravity"] = false
	if err := config.Save(path, config.Config{Copy: modes}); err != nil {
		t.Fatal(err)
	}
	code, stdout, stderr := runList(t, home, "sync")
	if code != 0 || !strings.Contains(stdout, "Every managed symlink and copy is in sync.") {
		t.Fatalf("sync with antigravity on symlinks: exit %d\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}

	if err := config.Save(path, config.Config{Copy: map[string]bool{"nope": true}}); err != nil {
		t.Fatal(err)
	}
	code, _, stderr = runList(t, home, "sync")
	if code != 1 || !strings.Contains(stderr, `copy: unknown harness "nope"`) {
		t.Fatalf("unknown harness: exit %d, stderr:\n%s", code, stderr)
	}
}

func TestSyncRecopiesEditedCopy(t *testing.T) {
	testenv.NeedsSymlinks(t)
	home := t.TempDir()
	writeSource(t, home)
	if code, _, stderr := runList(t, home, "sync"); code != 0 {
		t.Fatalf("sync: %s", stderr)
	}
	// Link every harness (Antigravity gets a copy), then edit the copy.
	copyPath := filepath.Join(home, ".gemini", "AGENTS.md")
	var stdout, stderr bytes.Buffer
	code := cli.RunWith([]string{"link"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)), Cwd: home,
		Stdin: strings.NewReader("yes\n"), Stdout: &stdout, Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("link: %s", stderr.String())
	}
	mustWriteFile(t, copyPath, "edited by hand\n")

	code, out, errOut := runList(t, home, "sync")
	if code != 0 {
		t.Fatalf("sync exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "re-copied ~/.gemini/AGENTS.md") {
		t.Errorf("stdout:\n%s", out)
	}
	got, err := os.ReadFile(copyPath)
	if err != nil || string(got) != "# Shared instructions\n" {
		t.Errorf("copy = %q, %v", got, err)
	}
	code, out, _ = runList(t, home, "sync")
	if code != 0 || !strings.Contains(out, "No changes made.") {
		t.Errorf("second sync: exit %d\n%s", code, out)
	}
}
