package plan

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

// copyFixture installs the instructions and global/why into a store and
// returns the fixture with the Antigravity harness, which holds copies.
func copyFixture(t *testing.T) (storeFixture, harness.Harness) {
	t.Helper()
	f := newStoreFixture(t)
	f.install(t, "instructions", "skills/global/why")
	h := harnessByID(t, f.ctx, "antigravity")
	if !h.Copy {
		t.Fatal("antigravity does not default to copies")
	}
	return f, h
}

func whyCell(f storeFixture, h harness.Harness) SkillCell {
	return SkillCell{
		Skill: "why", HarnessID: h.ID, HarnessName: h.Name,
		Source: f.path("skills/global/why"),
		Target: filepath.Join(h.SkillsDir, "why"),
		Copy:   h.Copy,
	}
}

func status(t *testing.T, f storeFixture, target, source string, copy bool) Status {
	t.Helper()
	ledger, err := LoadLedger(f.ctx.Store)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ledger.Status(target, source, copy)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCopyLifecycle(t *testing.T) {
	f, h := copyFixture(t)
	cell := whyCell(f, h)
	var stdout, stderr bytes.Buffer

	// Link: instructions and the skill are copied and recorded.
	if err := CreateLinks([]harness.Harness{h}, f.ctx, &stdout, &stderr); err != nil {
		t.Fatalf("CreateLinks: %v", err)
	}
	if err := CreateSkillLinks([]SkillCell{cell}, f.ctx, &stdout, &stderr); err != nil {
		t.Fatalf("CreateSkillLinks: %v", err)
	}
	if !strings.Contains(stdout.String(), "created copy ~/.gemini/AGENTS.md") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if info, err := os.Lstat(h.Target); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("%s is not a regular file: %v", h.Target, err)
	}
	if got := readFile(t, filepath.Join(cell.Target, "SKILL.md")); got != "# why v1\n" {
		t.Errorf("copied skill = %q", got)
	}
	m := f.manifest(t)
	if c, ok := m.FindCopy(h.Target); !ok || c.ID != "instructions" {
		t.Errorf("instructions copy record = %+v, %v", c, ok)
	}
	if c, ok := m.FindCopy(cell.Target); !ok || c.ID != "skills/global/why" {
		t.Errorf("skill copy record = %+v, %v", c, ok)
	}
	if s := status(t, f, cell.Target, cell.Source, true); !s.Synced() || !s.Copy {
		t.Errorf("status after copy = %+v", s)
	}

	// Someone edits the copy: it is stale and edited, and sync restores it.
	putFile(t, filepath.Join(cell.Target, "SKILL.md"), "# edited in place\n")
	if s := status(t, f, cell.Target, cell.Source, true); !s.Stale || !s.Edited {
		t.Errorf("status after edit = %+v", s)
	}
	p, err := Sync(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Instructions) != 0 || len(p.Skills) != 1 || p.Skills[0].Target != cell.Target {
		t.Fatalf("sync plan = %+v", p)
	}
	review := RenderSyncPlan(p, f.ctx)
	if !strings.Contains(review, "~/.gemini/config/skills/why: copy of ~/.loadout/skills/global/why") {
		t.Errorf("review:\n%s", review)
	}
	stdout.Reset()
	if err := ApplySync(p, f.ctx, &stdout, &stderr); err != nil {
		t.Fatalf("ApplySync: %v", err)
	}
	if got := readFile(t, filepath.Join(cell.Target, "SKILL.md")); got != "# why v1\n" {
		t.Errorf("synced skill = %q", got)
	}
	if !strings.Contains(stdout.String(), "re-copied ~/.gemini/config/skills/why") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if s := status(t, f, cell.Target, cell.Source, true); !s.Synced() || s.Edited {
		t.Errorf("status after sync = %+v", s)
	}
	noLeftovers(t, filepath.Dir(cell.Target))

	// A store edit makes the copy stale too.
	putFile(t, f.ctx.SourceFile, "rules edited in the store\n")
	if p, err := Sync(f.ctx); err != nil || len(p.Instructions) != 1 {
		t.Fatalf("sync plan after store edit = %+v, %v", p, err)
	}

	// Unlink removes the copies and their records.
	stdout.Reset()
	if err := RemoveManagedLinks([]harness.Harness{h}, f.ctx, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if err := RemoveManagedSkillLinks([]SkillCell{cell}, f.ctx, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{h.Target, cell.Target} {
		if _, err := os.Lstat(target); !harness.MissingPath(err) {
			t.Errorf("%s still exists: %v", target, err)
		}
	}
	if m := f.manifest(t); len(m.Copies) != 0 {
		t.Errorf("copy records left: %+v", m.Copies)
	}
	if !strings.Contains(stdout.String(), "removed managed copy ~/.gemini/AGENTS.md") {
		t.Errorf("stdout = %q", stdout.String())
	}
}

func TestCopyNeverTouchesUnrecordedPaths(t *testing.T) {
	f, h := copyFixture(t)
	cell := whyCell(f, h)
	// An identical but unrecorded copy is not managed.
	putFile(t, filepath.Join(cell.Target, "SKILL.md"), "# why v1\n")

	if s := status(t, f, cell.Target, cell.Source, true); s.State != harness.Path {
		t.Fatalf("status = %+v, want an unmanaged path", s)
	}
	if _, err := SkillLinks([]SkillCell{cell}, f.ctx.Store); err == nil || !strings.Contains(err.Error(), "refusing to replace existing path") {
		t.Errorf("SkillLinks error = %v", err)
	}
	if p, err := Sync(f.ctx); err != nil || !p.Empty() {
		t.Errorf("sync plan = %+v, %v; want empty", p, err)
	}
	unlink, err := SkillUnlinks([]SkillCell{cell}, f.ctx.Store)
	if err != nil || len(unlink.ToRemove) != 0 || len(unlink.Unmanaged) != 1 {
		t.Errorf("unlink plan = %+v, %v", unlink, err)
	}
}

func TestCopySyncConvertsForm(t *testing.T) {
	f, h := copyFixture(t)
	cell := whyCell(f, h)
	var stdout, stderr bytes.Buffer

	// A managed symlink in a copy harness is stale and becomes a copy.
	symlink(t, cell.Source, cell.Target)
	plan, err := SkillLinks([]SkillCell{cell}, f.ctx.Store)
	if err != nil || len(plan.ToSync) != 1 || len(plan.ToCreate) != 0 {
		t.Fatalf("link plan = %+v, %v", plan, err)
	}
	if err := ApplySkills(plan, f.ctx, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(cell.Target); err != nil || !info.IsDir() {
		t.Fatalf("%s is not a copied directory: %v", cell.Target, err)
	}
	if !strings.Contains(stdout.String(), "replaced managed symlink with a copy") {
		t.Errorf("stdout = %q", stdout.String())
	}

	// Switching the harness to symlinks turns the copy back into a link.
	ctx, err := f.ctx.WithCopy(map[string]bool{h.ID: false})
	if err != nil {
		t.Fatal(err)
	}
	p, err := Sync(ctx)
	if err != nil || len(p.Skills) != 1 {
		t.Fatalf("sync plan = %+v, %v", p, err)
	}
	if err := ApplySync(p, ctx, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := readLink(t, cell.Target); got != cell.Source {
		t.Errorf("link = %q, want %q", got, cell.Source)
	}
	if _, ok := f.manifest(t).FindCopy(cell.Target); ok {
		t.Error("copy record kept after converting to a symlink")
	}
	noLeftovers(t, filepath.Dir(cell.Target))
}

func TestCopyRefusesSymlinksInSource(t *testing.T) {
	f, h := copyFixture(t)
	cell := whyCell(f, h)
	testenv.Symlink(t, "SKILL.md", filepath.Join(cell.Source, "alias.md"))
	var stdout, stderr bytes.Buffer
	err := CreateSkillLinks([]SkillCell{cell}, f.ctx, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "not a regular file or directory") {
		t.Fatalf("CreateSkillLinks error = %v", err)
	}
	if _, err := os.Lstat(cell.Target); !harness.MissingPath(err) {
		t.Errorf("a partial copy was left: %v", err)
	}
	noLeftovers(t, filepath.Dir(cell.Target))
}

func TestCopyKeepsExecutableBit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no executable bit")
	}
	f, h := copyFixture(t)
	cell := whyCell(f, h)
	script := filepath.Join(cell.Source, "scripts", "run.sh")
	putFile(t, script, "#!/bin/sh\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := CreateSkillLinks([]SkillCell{cell}, f.ctx, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(cell.Target, "scripts", "run.sh"))
	if err != nil || info.Mode().Perm()&0o100 == 0 {
		t.Errorf("copied script mode = %v, %v", info, err)
	}
}

func TestStoreUpdateRecopiesAndDeleteRemovesCopies(t *testing.T) {
	f, h := copyFixture(t)
	cell := whyCell(f, h)
	var stdout, stderr bytes.Buffer
	if err := CreateSkillLinks([]SkillCell{cell}, f.ctx, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}

	putFile(t, filepath.Join(f.srcRoot, "skills", "global", "why", "SKILL.md"), "# why v2\n")
	p := f.plan(t, StoreRequest{Update: []string{"skills/global/why"}})
	if len(p.Update) != 1 || len(p.Update[0].Copies) != 1 {
		t.Fatalf("update plan = %+v", p.Update)
	}
	if review := RenderStorePlan(p, f.ctx); !strings.Contains(review, "re-copy into ~/.gemini/config/skills/why") {
		t.Errorf("review:\n%s", review)
	}
	out, _ := f.apply(t, p)
	if got := readFile(t, filepath.Join(cell.Target, "SKILL.md")); got != "# why v2\n" {
		t.Errorf("copy after update = %q", got)
	}
	if !strings.Contains(out, "re-copied ~/.gemini/config/skills/why") {
		t.Errorf("stdout = %q", out)
	}
	hash, _ := store.Hash(cell.Target)
	if c, _ := f.manifest(t).FindCopy(cell.Target); c.Hash != hash {
		t.Errorf("recorded hash %s, copy hash %s", c.Hash, hash)
	}

	d := f.plan(t, StoreRequest{Delete: []string{"skills/global/why"}})
	if len(d.Delete) != 1 || len(d.Delete[0].Links) != 1 || !d.Delete[0].Links[0].Copy {
		t.Fatalf("delete plan = %+v", d.Delete)
	}
	if review := RenderStorePlan(d, f.ctx); !strings.Contains(review, "remove managed copy ~/.gemini/config/skills/why") {
		t.Errorf("review:\n%s", review)
	}
	f.apply(t, d)
	if _, err := os.Lstat(cell.Target); !harness.MissingPath(err) {
		t.Errorf("copy still exists after delete: %v", err)
	}
	if m := f.manifest(t); len(m.Copies) != 0 {
		t.Errorf("copy records left: %+v", m.Copies)
	}
}

// noLeftovers fails if a .loadout-* staging entry was left in dir.
func noLeftovers(t *testing.T, dir string) {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(dir, ".loadout-*"))
	if len(matches) > 0 {
		t.Errorf("staging entries left: %v", matches)
	}
}
