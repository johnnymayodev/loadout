package plan

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

func putFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// storeFixture is a test context plus a local source repository holding the
// instructions file and the skills global/why and go/testing.
type storeFixture struct {
	ctx     harness.Context
	srcRoot string
	src     *catalog.Source
}

func newStoreFixture(t *testing.T) storeFixture {
	t.Helper()
	ctx := testContext(t)
	root := t.TempDir()
	putFile(t, filepath.Join(root, "AGENTS.global.md"), "rules v1\n")
	putFile(t, filepath.Join(root, "skills", "global", "why", "SKILL.md"), "# why v1\n")
	putFile(t, filepath.Join(root, "skills", "go", "testing", "SKILL.md"), "# testing v1\n")
	src, err := catalog.LocalSource(root)
	if err != nil {
		t.Fatal(err)
	}
	return storeFixture{ctx: ctx, srcRoot: root, src: src}
}

func (f storeFixture) plan(t *testing.T, req StoreRequest) StorePlan {
	t.Helper()
	p, err := Store(f.ctx, f.src, req)
	if err != nil {
		t.Fatalf("Store(%+v): %v", req, err)
	}
	return p
}

func (f storeFixture) apply(t *testing.T, p StorePlan) (string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := ApplyStore(p, f.ctx, &stdout, &stderr); err != nil {
		t.Fatalf("ApplyStore: %v\nstderr:\n%s", err, stderr.String())
	}
	return stdout.String(), stderr.String()
}

func (f storeFixture) install(t *testing.T, ids ...string) {
	t.Helper()
	f.apply(t, f.plan(t, StoreRequest{Install: ids}))
}

func (f storeFixture) manifest(t *testing.T) store.Manifest {
	t.Helper()
	m, err := store.LoadManifest(f.ctx.Store)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func (f storeFixture) path(id string) string {
	path, _ := store.ItemPath(f.ctx.Store, id)
	return path
}

func ids(changes []StoreChange) []string {
	var out []string
	for _, c := range changes {
		out = append(out, c.ID)
	}
	return out
}

func harnessByID(t *testing.T, ctx harness.Context, id string) harness.Harness {
	t.Helper()
	for _, h := range ctx.Harnesses {
		if h.ID == id {
			return h
		}
	}
	t.Fatalf("no harness %q", id)
	return harness.Harness{}
}

// noTempDirs fails if a .tmp-* staging directory was left in the store.
func noTempDirs(t *testing.T, storeDir string) {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(storeDir, ".tmp-*"))
	if len(matches) > 0 {
		t.Errorf("temporary directories left in the store: %v", matches)
	}
}

func TestStoreInstall(t *testing.T) {
	f := newStoreFixture(t)
	p := f.plan(t, StoreRequest{Install: []string{"instructions", "skills/global/why"}})
	if got := strings.Join(ids(p.Install), ","); got != "instructions,skills/global/why" {
		t.Fatalf("Install = %s", got)
	}

	review := RenderStorePlan(p, f.ctx)
	for _, want := range []string{"Store plan: ~/.loadout", "Source: local:" + f.srcRoot, "  Download:\n    instructions\n    skills/global/why"} {
		if !strings.Contains(review, want) {
			t.Errorf("review missing %q:\n%s", want, review)
		}
	}

	stdout, _ := f.apply(t, p)
	if !strings.Contains(stdout, "installed ~/.loadout/skills/global/why") {
		t.Errorf("stdout = %q", stdout)
	}
	if got := readFile(t, f.ctx.SourceFile); got != "rules v1\n" {
		t.Errorf("instructions = %q", got)
	}
	if got := readFile(t, filepath.Join(f.ctx.Store, "skills", "global", "why", "SKILL.md")); got != "# why v1\n" {
		t.Errorf("why = %q", got)
	}
	m := f.manifest(t)
	for _, id := range []string{"instructions", "skills/global/why"} {
		e, ok := m.Find(id)
		if !ok || e.Source != "local:"+f.srcRoot {
			t.Errorf("manifest entry %s = %+v, %v", id, e, ok)
		}
		if edited, err := store.HasLocalEdits(f.ctx.Store, e); err != nil || edited {
			t.Errorf("%s reports local edits right after install: %v, %v", id, edited, err)
		}
	}
	noTempDirs(t, f.ctx.Store)
}

func TestStoreInstallExistingUnmanagedPath(t *testing.T) {
	f := newStoreFixture(t)
	// An identical copy is adopted; a different one is left untouched.
	putFile(t, f.path("skills/global/why")+"/SKILL.md", "# why v1\n")
	putFile(t, f.path("skills/go/testing")+"/SKILL.md", "# hand-made\n")

	p := f.plan(t, StoreRequest{Install: []string{"skills/global/why", "skills/go/testing"}})
	if len(p.Install) != 0 || strings.Join(ids(p.Adopt), ",") != "skills/global/why" || strings.Join(ids(p.Skipped), ",") != "skills/go/testing" {
		t.Fatalf("plan = install %v, adopt %v, skipped %v", ids(p.Install), ids(p.Adopt), ids(p.Skipped))
	}
	review := RenderStorePlan(p, f.ctx)
	for _, want := range []string{"Record identical existing copies as managed (no copy):", "Leave untouched (already in the store, differs from the source, not managed):\n    ~/.loadout/skills/go/testing"} {
		if !strings.Contains(review, want) {
			t.Errorf("review missing %q:\n%s", want, review)
		}
	}

	stdout, _ := f.apply(t, p)
	if !strings.Contains(stdout, "adopted identical copy ~/.loadout/skills/global/why") {
		t.Errorf("stdout = %q", stdout)
	}
	m := f.manifest(t)
	if _, ok := m.Find("skills/global/why"); !ok {
		t.Error("adopted item missing from the manifest")
	}
	if _, ok := m.Find("skills/go/testing"); ok {
		t.Error("skipped item was recorded in the manifest")
	}
	if got := readFile(t, f.path("skills/go/testing")+"/SKILL.md"); got != "# hand-made\n" {
		t.Errorf("skipped item was changed: %q", got)
	}
}

func TestStoreUpdate(t *testing.T) {
	f := newStoreFixture(t)
	f.install(t, "instructions", "skills/global/why", "skills/go/testing")

	// why changes upstream and has local edits; instructions changes upstream
	// only; testing is unchanged.
	putFile(t, filepath.Join(f.srcRoot, "skills", "global", "why", "SKILL.md"), "# why v2\n")
	putFile(t, filepath.Join(f.srcRoot, "AGENTS.global.md"), "rules v2\n")
	putFile(t, f.path("skills/global/why")+"/SKILL.md", "# my edit\n")

	p := f.plan(t, StoreRequest{Update: []string{"instructions", "skills/global/why", "skills/go/testing"}})
	if strings.Join(ids(p.Update), ",") != "instructions,skills/global/why" || strings.Join(ids(p.UpToDate), ",") != "skills/go/testing" {
		t.Fatalf("plan = update %v, up to date %v", ids(p.Update), ids(p.UpToDate))
	}
	if p.Update[0].LocalEdits || !p.Update[1].LocalEdits {
		t.Errorf("LocalEdits = %v, %v; want false, true", p.Update[0].LocalEdits, p.Update[1].LocalEdits)
	}
	review := RenderStorePlan(p, f.ctx)
	for _, want := range []string{"WARNING: these items have local edits that will be lost:\n    skills/global/why at ~/.loadout/skills/global/why", "Already up to date: skills/go/testing"} {
		if !strings.Contains(review, want) {
			t.Errorf("review missing %q:\n%s", want, review)
		}
	}

	// A managed link keeps working across the swap.
	link := filepath.Join(harnessByID(t, f.ctx, "claude").SkillsDir, "why")
	symlink(t, f.path("skills/global/why"), link)

	f.apply(t, p)
	if got := readFile(t, filepath.Join(link, "SKILL.md")); got != "# why v2\n" {
		t.Errorf("why through the link = %q", got)
	}
	if got := readFile(t, f.ctx.SourceFile); got != "rules v2\n" {
		t.Errorf("instructions = %q", got)
	}
	for _, id := range []string{"instructions", "skills/global/why"} {
		e, _ := f.manifest(t).Find(id)
		if edited, err := store.HasLocalEdits(f.ctx.Store, e); err != nil || edited {
			t.Errorf("%s reports local edits after update: %v, %v", id, edited, err)
		}
	}
	noTempDirs(t, f.ctx.Store)
}

func TestStoreDelete(t *testing.T) {
	f := newStoreFixture(t)
	f.install(t, "instructions", "skills/global/why", "skills/go/testing")
	why := f.path("skills/global/why")
	testingDir := f.path("skills/go/testing")

	claude := harnessByID(t, f.ctx, "claude")
	codex := harnessByID(t, f.ctx, "codex")
	cursor := harnessByID(t, f.ctx, "cursor")
	pi := harnessByID(t, f.ctx, "pi")

	symlink(t, testingDir, filepath.Join(claude.SkillsDir, "testing"))
	symlink(t, testingDir, filepath.Join(pi.SkillsDir, "testing"))
	symlink(t, "/elsewhere/testing", filepath.Join(codex.SkillsDir, "testing"))
	if err := os.MkdirAll(filepath.Join(cursor.SkillsDir, "testing"), 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, f.ctx.SourceFile, claude.Target)
	putFile(t, filepath.Join(testingDir, "notes.md"), "local edit\n")

	p := f.plan(t, StoreRequest{Delete: []string{"skills/go/testing", "instructions"}})
	if len(p.Delete) != 2 {
		t.Fatalf("Delete = %v", ids(p.Delete))
	}
	review := RenderStorePlan(p, f.ctx)
	for _, want := range []string{
		"Delete from the store, after removing their managed links in every harness:\n    skills/go/testing",
		"      remove managed symlink ~/.claude/skills/testing",
		"      remove managed symlink ~/.pi/agent/skills/testing",
		"      leave untouched (not a managed symlink): ~/.agents/skills/testing",
		"      leave untouched (not a managed symlink): ~/.cursor/skills/testing",
		"      remove managed symlink ~/.claude/CLAUDE.md",
		"WARNING: these items have local edits that will be lost:\n    skills/go/testing",
	} {
		if !strings.Contains(review, want) {
			t.Errorf("review missing %q:\n%s", want, review)
		}
	}

	f.apply(t, p)
	for _, gone := range []string{testingDir, filepath.Dir(testingDir), filepath.Join(claude.SkillsDir, "testing"), filepath.Join(pi.SkillsDir, "testing"), claude.Target, f.ctx.SourceFile} {
		if _, err := os.Lstat(gone); !os.IsNotExist(err) {
			t.Errorf("%s still exists: %v", gone, err)
		}
	}
	for _, kept := range []string{why, filepath.Join(codex.SkillsDir, "testing"), filepath.Join(cursor.SkillsDir, "testing")} {
		if _, err := os.Lstat(kept); err != nil {
			t.Errorf("%s was removed: %v", kept, err)
		}
	}
	m := f.manifest(t)
	if len(m.Items) != 1 || m.Items[0].ID != "skills/global/why" {
		t.Errorf("manifest = %+v", m)
	}
	noTempDirs(t, f.ctx.Store)
}

func TestStoreDeleteWithoutSource(t *testing.T) {
	f := newStoreFixture(t)
	f.install(t, "skills/global/why")
	p, err := Store(f.ctx, nil, StoreRequest{Delete: []string{"skills/global/why"}})
	if err != nil {
		t.Fatalf("Store: %v", err)
	}
	f.apply(t, p)
	if _, err := os.Lstat(filepath.Join(f.ctx.Store, "skills")); !os.IsNotExist(err) {
		t.Errorf("empty skills directory was kept: %v", err)
	}
}

func TestStorePlanErrors(t *testing.T) {
	f := newStoreFixture(t)
	f.install(t, "skills/global/why")
	putFile(t, filepath.Join(f.srcRoot, "skills", "other", "why", "SKILL.md"), "# duplicate\n")

	cases := map[string]struct {
		src     *catalog.Source
		req     StoreRequest
		wantErr string
	}{
		"requested twice": {f.src, StoreRequest{Install: []string{"instructions"}, Delete: []string{"instructions"}}, "item requested twice: instructions"},
		"unavailable":     {f.src, StoreRequest{Install: []string{"skills/go/testing", "skills/global/why"}}, "skills/global/why is unavailable"},
		"not installed":   {f.src, StoreRequest{Update: []string{"skills/go/testing"}}, "not installed: skills/go/testing"},
		"delete missing":  {f.src, StoreRequest{Delete: []string{"instructions"}}, "not installed: instructions"},
		"not in catalog":  {f.src, StoreRequest{Install: []string{"skills/go/missing"}}, "not in the source catalog: skills/go/missing"},
		"no source":       {nil, StoreRequest{Install: []string{"instructions"}}, "no source to install or update from"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Store(f.ctx, tc.src, tc.req)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Store error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}

	if err := os.RemoveAll(filepath.Join(f.srcRoot, "skills", "other")); err != nil {
		t.Fatal(err)
	}
	if _, err := Store(f.ctx, f.src, StoreRequest{Install: []string{"skills/global/why"}}); err == nil || !strings.Contains(err.Error(), "already installed: skills/global/why") {
		t.Errorf("reinstall error = %v", err)
	}
}

// failRename makes the nth call to rename (1-based) fail.
func failRename(t *testing.T, n int) {
	t.Helper()
	calls := 0
	rename = func(from, to string) error {
		calls++
		if calls == n {
			return errors.New("injected rename failure")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
}

func applyErr(t *testing.T, f storeFixture, p StorePlan) (string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := ApplyStore(p, f.ctx, &stdout, &stderr)
	return stderr.String(), err
}

func TestStoreRollback(t *testing.T) {
	t.Run("install keeps earlier items and stops", func(t *testing.T) {
		f := newStoreFixture(t)
		p := f.plan(t, StoreRequest{Install: []string{"instructions", "skills/global/why", "skills/go/testing"}})
		failRename(t, 2)
		stderr, err := applyErr(t, f, p)
		if err == nil || !strings.Contains(stderr, "stopped at skills/global/why; it was rolled back") {
			t.Fatalf("ApplyStore = %v, stderr %q", err, stderr)
		}
		m := f.manifest(t)
		if len(m.Items) != 1 || m.Items[0].ID != "instructions" {
			t.Errorf("manifest = %+v, want only instructions", m)
		}
		for _, id := range []string{"skills/global/why", "skills/go/testing"} {
			if _, err := os.Lstat(f.path(id)); !os.IsNotExist(err) {
				t.Errorf("%s exists after a failed install: %v", id, err)
			}
		}
		noTempDirs(t, f.ctx.Store)
	})

	t.Run("update restores the old copy", func(t *testing.T) {
		f := newStoreFixture(t)
		f.install(t, "skills/global/why")
		before := f.manifest(t)
		putFile(t, filepath.Join(f.srcRoot, "skills", "global", "why", "SKILL.md"), "# why v2\n")
		p := f.plan(t, StoreRequest{Update: []string{"skills/global/why"}})

		// Call 1 moves the old copy aside; call 2 moves the new one in.
		failRename(t, 2)
		if _, err := applyErr(t, f, p); err == nil {
			t.Fatal("ApplyStore unexpectedly succeeded")
		}
		if got := readFile(t, f.path("skills/global/why")+"/SKILL.md"); got != "# why v1\n" {
			t.Errorf("why = %q, want the old copy restored", got)
		}
		if after := f.manifest(t); after.Items[0] != before.Items[0] {
			t.Errorf("manifest changed: %+v", after)
		}
		noTempDirs(t, f.ctx.Store)
	})

	t.Run("delete re-creates removed links", func(t *testing.T) {
		f := newStoreFixture(t)
		f.install(t, "skills/global/why")
		link := filepath.Join(harnessByID(t, f.ctx, "claude").SkillsDir, "why")
		symlink(t, f.path("skills/global/why"), link)
		p := f.plan(t, StoreRequest{Delete: []string{"skills/global/why"}})

		failRename(t, 1)
		if _, err := applyErr(t, f, p); err == nil {
			t.Fatal("ApplyStore unexpectedly succeeded")
		}
		if dest, err := os.Readlink(link); err != nil || dest != f.path("skills/global/why") {
			t.Errorf("link = %q, %v; want it re-created", dest, err)
		}
		if _, ok := f.manifest(t).Find("skills/global/why"); !ok {
			t.Error("item was removed from the manifest")
		}
		if _, err := os.Stat(f.path("skills/global/why") + "/SKILL.md"); err != nil {
			t.Errorf("item content was removed: %v", err)
		}
	})
}
