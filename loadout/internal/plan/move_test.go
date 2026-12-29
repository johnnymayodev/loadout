package plan

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func readLink(t *testing.T, path string) string {
	t.Helper()
	dest, err := os.Readlink(path)
	if err != nil {
		t.Fatal(err)
	}
	return dest
}

// moveFixture installs the instructions and two skills, links the
// instructions and why into Claude, and adds a foreign link into Codex.
func moveFixture(t *testing.T) (storeFixture, string) {
	t.Helper()
	f := newStoreFixture(t)
	f.install(t, "instructions", "skills/global/why", "skills/go/testing")
	claude := harnessByID(t, f.ctx, "claude")
	codex := harnessByID(t, f.ctx, "codex")
	symlink(t, f.ctx.SourceFile, claude.Target)
	symlink(t, f.path("skills/global/why"), filepath.Join(claude.SkillsDir, "why"))
	symlink(t, "/elsewhere/testing", filepath.Join(codex.SkillsDir, "testing"))
	return f, filepath.Join(f.ctx.Home, "stores", "agents")
}

func applyMove(t *testing.T, f storeFixture, p MovePlan, save func() error) (string, string, error) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	err := ApplyMove(p, f.ctx, save, &stdout, &stderr)
	return stdout.String(), stderr.String(), err
}

func TestMove(t *testing.T) {
	f, to := moveFixture(t)
	claude := harnessByID(t, f.ctx, "claude")
	codex := harnessByID(t, f.ctx, "codex")
	// A hand-made file in the store, linked by hand, moves and relinks too.
	putFile(t, filepath.Join(f.ctx.Store, "notes.md"), "mine\n")
	symlink(t, filepath.Join(f.ctx.Store, "notes.md"), filepath.Join(codex.SkillsDir, "notes"))

	p, err := Move(f.ctx, to)
	if err != nil {
		t.Fatalf("Move: %v", err)
	}
	if !p.Exists || p.Switch != "" || len(p.Links) != 3 {
		t.Fatalf("plan = %+v", p)
	}
	review := RenderMovePlan(p, f.ctx, "~/.config/loadout/config.json")
	for _, want := range []string{
		"Move the store: ~/.loadout → ~/stores/agents",
		"    ~/.claude/CLAUDE.md → ~/stores/agents/AGENTS.global.md",
		"    ~/.claude/skills/why → ~/stores/agents/skills/global/why",
		"    ~/.agents/skills/notes → ~/stores/agents/notes.md",
		"  Save the store path in ~/.config/loadout/config.json",
	} {
		if !strings.Contains(review, want) {
			t.Errorf("review missing %q:\n%s", want, review)
		}
	}

	saved := 0
	stdout, _, err := applyMove(t, f, p, func() error { saved++; return nil })
	if err != nil {
		t.Fatalf("ApplyMove: %v", err)
	}
	if saved != 1 {
		t.Errorf("save called %d times", saved)
	}
	if !strings.Contains(stdout, "moved ~/.loadout to ~/stores/agents\n") {
		t.Errorf("stdout = %q", stdout)
	}
	if _, err := os.Lstat(f.ctx.Store); !os.IsNotExist(err) {
		t.Errorf("old store still exists: %v", err)
	}
	if got := readFile(t, filepath.Join(to, "skills", "go", "testing", "SKILL.md")); got != "# testing v1\n" {
		t.Errorf("moved skill = %q", got)
	}
	for target, want := range map[string]string{
		claude.Target:                             filepath.Join(to, "AGENTS.global.md"),
		filepath.Join(claude.SkillsDir, "why"):    filepath.Join(to, "skills", "global", "why"),
		filepath.Join(codex.SkillsDir, "notes"):   filepath.Join(to, "notes.md"),
		filepath.Join(codex.SkillsDir, "testing"): filepath.FromSlash("/elsewhere/testing"),
	} {
		if got := readLink(t, target); got != want {
			t.Errorf("%s → %s, want %s", target, got, want)
		}
	}
}

func TestMoveRejects(t *testing.T) {
	f, _ := moveFixture(t)
	file := filepath.Join(f.ctx.Home, "file")
	putFile(t, file, "x\n")
	full := filepath.Join(f.ctx.Home, "full")
	putFile(t, filepath.Join(full, "x"), "x\n")
	empty := filepath.Join(f.ctx.Home, "empty")
	if err := os.Mkdir(empty, 0o755); err != nil {
		t.Fatal(err)
	}

	for path, want := range map[string]string{
		f.ctx.Store:                          "inside the current store",
		filepath.Join(f.ctx.Store, "nested"): "inside the current store",
		file:                                 "exists and is not a directory",
		full:                                 "is not empty",
		"relative":                           "must be absolute",
	} {
		if _, err := Move(f.ctx, path); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Move(%s) error = %v, want %q", path, err, want)
		}
	}
	if _, err := Move(f.ctx, empty); err != nil {
		t.Errorf("Move(empty dir): %v", err)
	}
}

func TestMoveIntoEmptyDirectory(t *testing.T) {
	f, to := moveFixture(t)
	if err := os.MkdirAll(to, 0o755); err != nil {
		t.Fatal(err)
	}
	p, err := Move(f.ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := applyMove(t, f, p, func() error { return nil }); err != nil {
		t.Fatalf("ApplyMove: %v", err)
	}
	if got := readFile(t, filepath.Join(to, "AGENTS.global.md")); got != "rules v1\n" {
		t.Errorf("moved instructions = %q", got)
	}
}

func TestMoveSwitchesFromClone(t *testing.T) {
	f, to := moveFixture(t)
	if err := os.Mkdir(filepath.Join(f.ctx.Store, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	claude := harnessByID(t, f.ctx, "claude")

	p, err := Move(f.ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	if p.Switch != "a git clone" || len(p.Links) != 0 {
		t.Fatalf("plan = %+v", p)
	}
	review := RenderMovePlan(p, f.ctx, "cfg")
	if !strings.Contains(review, "~/.loadout is a git clone; it stays where it is, and links into it are left alone.") {
		t.Errorf("review = %s", review)
	}
	saved := false
	stdout, _, err := applyMove(t, f, p, func() error { saved = true; return nil })
	if err != nil || !saved {
		t.Fatalf("ApplyMove = %v, saved %v", err, saved)
	}
	if stdout != "now using ~/stores/agents as the store\n" {
		t.Errorf("stdout = %q", stdout)
	}
	if _, err := os.Lstat(f.ctx.SourceFile); err != nil {
		t.Errorf("clone was touched: %v", err)
	}
	if got := readLink(t, claude.Target); got != f.ctx.SourceFile {
		t.Errorf("link into the clone changed: %s", got)
	}
}

func TestMoveMissingStore(t *testing.T) {
	ctx := testContext(t)
	claude := harnessByID(t, ctx, "claude")
	symlink(t, ctx.SourceFile, claude.Target) // dangling
	to := filepath.Join(ctx.Home, "store")

	p, err := Move(ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	if p.Exists || len(p.Links) != 1 {
		t.Fatalf("plan = %+v", p)
	}
	if review := RenderMovePlan(p, ctx, "cfg"); !strings.Contains(review, "~/.loadout does not exist; there is nothing to move.") {
		t.Errorf("review = %s", review)
	}
	var stdout, stderr bytes.Buffer
	if err := ApplyMove(p, ctx, func() error { return nil }, &stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	if got := readLink(t, claude.Target); got != filepath.Join(to, "AGENTS.global.md") {
		t.Errorf("link = %s", got)
	}
}

// crossDevice makes renames of the store fail as if across filesystems.
func crossDevice(t *testing.T, store string) {
	t.Helper()
	rename = func(from, to string) error {
		if from == store {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: syscall.EXDEV}
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
}

func TestMoveAcrossFilesystems(t *testing.T) {
	f, to := moveFixture(t)
	claude := harnessByID(t, f.ctx, "claude")
	script := filepath.Join(f.path("skills/global/why"), "run.sh")
	putFile(t, script, "#!/bin/sh\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	symlink(t, "skills/global/why", filepath.Join(f.ctx.Store, "why-link"))
	crossDevice(t, f.ctx.Store)

	p, err := Move(f.ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	stdout, _, err := applyMove(t, f, p, func() error {
		if _, err := os.Lstat(f.ctx.Store); err != nil {
			t.Errorf("old store removed before save: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("ApplyMove: %v", err)
	}
	for _, want := range []string{"copied ~/.loadout to ~/stores/agents\n", "removed the old store ~/.loadout\n"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout missing %q:\n%s", want, stdout)
		}
	}
	if _, err := os.Lstat(f.ctx.Store); !os.IsNotExist(err) {
		t.Errorf("old store still exists: %v", err)
	}
	if got := readLink(t, filepath.Join(to, "why-link")); got != filepath.FromSlash("skills/global/why") {
		t.Errorf("copied symlink = %s", got)
	}
	info, err := os.Stat(filepath.Join(to, "skills", "global", "why", "run.sh"))
	if err != nil || (info.Mode().Perm()&0o111 == 0 && runtime.GOOS != "windows") {
		t.Errorf("copied script = %v, %v", info, err)
	}
	if got := readLink(t, claude.Target); got != filepath.Join(to, "AGENTS.global.md") {
		t.Errorf("link = %s", got)
	}
}

// checkUnmoved asserts the store and Claude's links are as moveFixture left
// them.
func checkUnmoved(t *testing.T, f storeFixture, to string) {
	t.Helper()
	claude := harnessByID(t, f.ctx, "claude")
	if got := readFile(t, f.ctx.SourceFile); got != "rules v1\n" {
		t.Errorf("store instructions = %q", got)
	}
	if _, err := os.Lstat(to); !os.IsNotExist(err) {
		t.Errorf("new store exists: %v", err)
	}
	if got := readLink(t, claude.Target); got != f.ctx.SourceFile {
		t.Errorf("instructions link = %s", got)
	}
	if got := readLink(t, filepath.Join(claude.SkillsDir, "why")); got != f.path("skills/global/why") {
		t.Errorf("why link = %s", got)
	}
}

func TestMoveRollsBackWhenSaveFails(t *testing.T) {
	for _, cross := range []bool{false, true} {
		f, to := moveFixture(t)
		if cross {
			crossDevice(t, f.ctx.Store)
		}
		p, err := Move(f.ctx, to)
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = applyMove(t, f, p, func() error { return errors.New("disk full") })
		if err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Fatalf("cross=%v: error = %v", cross, err)
		}
		checkUnmoved(t, f, to)
		rename = os.Rename
	}
}

func TestMoveRollsBackWhenRelinkFails(t *testing.T) {
	f, to := moveFixture(t)
	p, err := Move(f.ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	failRename(t, 3) // the store, the first link, then the second link fails
	_, _, err = applyMove(t, f, p, func() error {
		t.Error("save called after a failed relink")
		return nil
	})
	if err == nil || !strings.Contains(err.Error(), "injected rename failure") {
		t.Fatalf("error = %v", err)
	}
	checkUnmoved(t, f, to)
	entries, _ := os.ReadDir(harnessByID(t, f.ctx, "claude").SkillsDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".loadout-") {
			t.Errorf("temporary link left behind: %s", e.Name())
		}
	}
}
