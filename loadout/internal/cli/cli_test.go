package cli_test

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/cli"
	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

// updateGolden rewrites the golden files with -update.
var updateGolden = flag.Bool("update", false, "rewrite testdata golden files")

// The golden files under testdata are captured from the TypeScript reference
// implementation (loadout.ts) with {{HOME}} standing in for the temporary
// home directory. Every scenario is compared byte for byte on stdout, stderr,
// and the exit code.

type scenario struct {
	name    string
	args    []string
	fixture func(t *testing.T, home string)
	stdin   func(home string) string
	links   bool // the command itself creates symlinks
}

var scenarios = []scenario{
	{name: "help", args: []string{"--help"}},
	{name: "unknown", args: []string{"bogus"}},
	{name: "home_unset", args: []string{"--list"}},
	{name: "home_relative", args: []string{"--list"}},
	{name: "list_none", args: []string{"--list"}, fixture: writeSource},
	{name: "list_all", args: []string{"--list", "--all"}, fixture: writeSource},
	{name: "list_claude", args: []string{"--list"}, fixture: sourceAndClaudeDir},
	{name: "picker_none", fixture: writeSource, stdin: constStdin("1\n")},
	{name: "picker_claude", fixture: sourceAndClaudeDir, stdin: constStdin("1\n")},
	{name: "picker_all", args: []string{"--all"}, fixture: writeSource, stdin: constStdin("1\n")},
	{name: "launch_invalid", stdin: constStdin("x\nq\n")},
	{name: "launch_skills_empty", stdin: constStdin("2\n")},
	{name: "skills_empty", args: []string{"skills", "--list"}},
	{name: "skills_list", args: []string{"skills", "--list", "--all"}, fixture: skillsWithManagedAndConflict},
	{name: "skills_link_yes", args: []string{"skills", "link", "git-release"}, fixture: writeSkills, stdin: constStdin("yes\n"), links: true},
	{name: "skills_link_unavailable", args: []string{"skills", "link", "synced"}, fixture: writeSkills, stdin: constStdin("yes\n"), links: true},
	{name: "skills_link_conflict", args: []string{"skills", "link", "git-release"}, fixture: skillsWithLinkConflict},
	{name: "skills_link_missing", args: []string{"skills", "link", "missing"}, fixture: writeSkills},
	{name: "skills_unlink_managed", args: []string{"skills", "unlink", "git-release"}, fixture: skillsWithManagedLink},
	{name: "skills_invalid_name", args: []string{"skills", "unlink", "../escape"}},
	{name: "skills_unknown", args: []string{"skills", "bogus"}},
	{name: "skills_help", args: []string{"skills", "--help"}},
	{name: "skills_link_flag", args: []string{"skills", "link", "--all"}},
	{name: "skills_unlink_help", args: []string{"skills", "unlink", "--help"}},
	{name: "skills_link_leading_dash", args: []string{"skills", "link", "--", "-leading-dash"}},
	{name: "link_decline", args: []string{"link"}, fixture: writeSource, stdin: constStdin("no\n")},
	{name: "link_eof", args: []string{"link"}, fixture: writeSource},
	{name: "link_yes", args: []string{"link"}, fixture: writeSource, stdin: constStdin("yes\n"), links: true},
	{name: "link_not_installed", args: []string{"link"}, fixture: handMadeSource},
	{name: "picker_not_installed", fixture: handMadeSource, stdin: constStdin("1\n")},
	{name: "link_unrelated_symlink", args: []string{"link"}, fixture: sourceAndUnrelatedSymlink},
	{name: "link_existing_path", args: []string{"link"}, fixture: sourceAndExistingPath},
	{name: "link_all_linked", args: []string{"link"}, fixture: sourceAndAllLinked},
	{name: "sync_converts", args: []string{"sync"}, fixture: sourceAndAllLinked},
	{name: "sync_none", args: []string{"sync"}, fixture: writeSource},
	{name: "link_codex_override", args: []string{"link"}, fixture: sourceAndCodexOverride, stdin: constStdin("yes\n"), links: true},
	{name: "unlink_none", args: []string{"unlink"}, fixture: writeSource},
	{name: "unlink_untouched", args: []string{"unlink"}, fixture: sourceAndUntouchedTarget},
	{name: "unlink_managed", args: []string{"unlink"}, fixture: sourceAndManagedLink},
	{name: "unlink_not_installed", args: []string{"unlink"}},
	{name: "skills_unlink_not_installed", args: []string{"skills", "unlink", "missing"}, fixture: writeSkills},
	{name: "skills_link_none_installed", args: []string{"skills", "link", "git-release"}},
	{name: "catalog_list_source", args: []string{"catalog", "--list", "--source", "src"}, fixture: catalogFixture},
	{name: "catalog_source_joined", args: []string{"--source=src", "catalog"}, fixture: catalogFixture},
	{name: "catalog_list_offline", args: []string{"catalog", "--list"}, fixture: catalogFixture},
	{name: "catalog_list_empty", args: []string{"catalog", "--list", "--source", "src"}, fixture: emptyCheckout},
	{name: "catalog_offline_empty", args: []string{"catalog", "--list"}},
	{name: "catalog_not_checkout", args: []string{"catalog", "--list", "--source", "empty"}, fixture: emptyDir},
	{name: "flag_bad_repo", args: []string{"catalog", "--list", "--repo", "foo"}},
	{name: "flag_missing_value", args: []string{"catalog", "--list", "--repo"}},
	{name: "flag_repeated", args: []string{"--source", "a", "--source=b", "catalog", "--list"}},
	{name: "flag_not_allowed", args: []string{"--list", "--repo", "a/b"}},
	{name: "flag_with_help", args: []string{"--repo", "a/b", "--help"}},
	{name: "catalog_unknown", args: []string{"catalog", "--all"}},
}

func TestHelpWithoutHome(t *testing.T) {
	for _, arg := range []string{"--help", "-h"} {
		var stdout, stderr bytes.Buffer
		code := cli.RunWith([]string{arg}, cli.Options{
			LookupEnv: func(string) (string, bool) { return "", false },
			Cwd:       t.TempDir(),
			Stdin:     strings.NewReader(""),
			Stdout:    &stdout,
			Stderr:    &stderr,
		})
		if code != 0 {
			t.Errorf("%s exit code = %d, want 0", arg, code)
		}
		if stderr.Len() != 0 {
			t.Errorf("%s stderr = %q, want empty", arg, stderr.String())
		}
		assertGolden(t, "help.stdout", stdout.String(), "")
	}
}

func TestGoldenScenarios(t *testing.T) {
	for _, sc := range scenarios {
		t.Run(sc.name, func(t *testing.T) {
			home := t.TempDir()
			if sc.fixture != nil {
				sc.fixture(t, home)
			}

			env := scenarioEnv(home)
			switch sc.name {
			case "home_unset":
				delete(env, "HOME")
			case "home_relative":
				env["HOME"] = "relative"
			}

			if sc.links {
				testenv.NeedsSymlinks(t)
			}

			stdin := ""
			if sc.stdin != nil {
				stdin = sc.stdin(home)
			}

			var stdout, stderr bytes.Buffer
			code := cli.RunWith(sc.args, cli.Options{
				LookupEnv:   lookupEnv(env),
				Cwd:         home,
				Stdin:       strings.NewReader(stdin),
				Stdout:      &stdout,
				Stderr:      &stderr,
				Interactive: false,
				CodeloadURL: notFoundServer(t),
			})

			if want := readGoldenExit(t, sc.name, code); code != want {
				t.Errorf("exit code = %d, want %d\nstderr:\n%s", code, want, stderr.String())
			}
			out := stdout.String()
			if sc.links && runtime.GOOS == "windows" {
				// scenarioEnv already created ~/.config for the config file.
				out = strings.Replace(out, "created directory ~/.config/opencode\n", "created directory ~/.config\n", 1)
			}
			assertGolden(t, sc.name+".stdout", out, home)
			assertGolden(t, sc.name+".stderr", stderr.String(), home)
		})
	}
}

// scenarioEnv mirrors the environment the reference suite runs the CLI with:
// an isolated home, no detectable executables, and every path override. On
// Windows it also configures the harnesses to use symlinks like the reference,
// unless the test wrote a config of its own.
func scenarioEnv(home string) map[string]string {
	path := config.Path(filepath.Join(home, ".config"))
	if _, err := os.Stat(path); os.IsNotExist(err) {
		if modes := linkModes(home); modes != nil {
			if err := config.Save(path, config.Config{Copy: modes}); err != nil {
				panic(err)
			}
		}
	}
	return map[string]string{
		"HOME":                home,
		"PATH":                "/nonexistent",
		"CODEX_HOME":          filepath.Join(home, ".codex"),
		"HERMES_HOME":         filepath.Join(home, ".hermes"),
		"PI_CONFIG_DIR":       filepath.Join(home, ".omp"),
		"OMP_PROFILE":         "",
		"PI_PROFILE":          "",
		"PI_CODING_AGENT_DIR": filepath.Join(home, ".omp", "agent"),
	}
}

// linkModes returns testenv.LinkModes for every harness.
func linkModes(home string) map[string]bool {
	ctx, err := harness.BuildContext(lookupEnv(map[string]string{"HOME": home}), home, "")
	if err != nil {
		panic(err)
	}
	return testenv.LinkModes(harness.IDs(ctx.Harnesses))
}

func lookupEnv(env map[string]string) harness.LookupEnv {
	return func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
}

func constStdin(input string) func(string) string {
	return func(string) string { return input }
}

func writeSource(t *testing.T, home string) {
	t.Helper()
	handMadeSource(t, home)
	install(t, home, store.InstructionsID)
}

// handMadeSource writes the instructions without listing them in the
// manifest.
func handMadeSource(t *testing.T, home string) {
	t.Helper()
	source := filepath.Join(home, harness.SourceDirName, harness.SourceFileName)
	mustMkdirAll(t, filepath.Dir(source))
	mustWriteFile(t, source, "# Shared instructions\n")
}

// install lists items already in the default store in its manifest.
func install(t *testing.T, home string, ids ...string) {
	t.Helper()
	installIn(t, filepath.Join(home, harness.SourceDirName), ids...)
}

// installIn lists items already in the store at dir in its manifest.
func installIn(t *testing.T, dir string, ids ...string) {
	t.Helper()
	m, err := store.LoadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range ids {
		path, err := store.ItemPath(dir, id)
		if err != nil {
			t.Fatal(err)
		}
		hash, err := store.Hash(path)
		if err != nil {
			t.Fatal(err)
		}
		m.Items = append(m.Items, store.Entry{ID: id, Source: "local:/src", Hash: hash})
	}
	if err := store.SaveManifest(dir, m); err != nil {
		t.Fatal(err)
	}
}

func sourceAndClaudeDir(t *testing.T, home string) {
	t.Helper()
	writeSource(t, home)
	mustMkdirAll(t, filepath.Join(home, ".claude"))
}

func sourceAndUnrelatedSymlink(t *testing.T, home string) {
	t.Helper()
	writeSource(t, home)
	mustWriteFile(t, filepath.Join(home, "other.md"), "other\n")
	mustMkdirAll(t, filepath.Join(home, ".claude"))
	mustSymlink(t, filepath.Join(home, "other.md"), filepath.Join(home, ".claude", "CLAUDE.md"))
}

func sourceAndExistingPath(t *testing.T, home string) {
	t.Helper()
	writeSource(t, home)
	mustMkdirAll(t, filepath.Join(home, ".claude"))
	mustWriteFile(t, filepath.Join(home, ".claude", "CLAUDE.md"), "user file\n")
}

func sourceAndManagedLink(t *testing.T, home string) {
	t.Helper()
	writeSource(t, home)
	mustMkdirAll(t, filepath.Join(home, ".config", "opencode"))
	mustSymlink(t, filepath.Join(home, harness.SourceDirName, harness.SourceFileName), filepath.Join(home, ".config", "opencode", "AGENTS.md"))
}

func sourceAndAllLinked(t *testing.T, home string) {
	t.Helper()
	writeSource(t, home)
	source := filepath.Join(home, harness.SourceDirName, harness.SourceFileName)
	targets := []string{
		filepath.Join(home, ".config", "opencode", "AGENTS.md"),
		filepath.Join(home, ".codex", "AGENTS.md"),
		filepath.Join(home, ".pi", "agent", "AGENTS.md"),
		filepath.Join(home, ".omp", "agent", "AGENTS.md"),
		filepath.Join(home, ".hermes", "AGENTS.md"),
		filepath.Join(home, ".claude", "CLAUDE.md"),
		filepath.Join(home, ".config", "muse", "AGENTS.md"),
		filepath.Join(home, ".grok", "AGENTS.md"),
		filepath.Join(home, ".gemini", "AGENTS.md"),
	}
	for _, target := range targets {
		mustMkdirAll(t, filepath.Dir(target))
		mustSymlink(t, source, target)
	}
}

func sourceAndCodexOverride(t *testing.T, home string) {
	t.Helper()
	writeSource(t, home)
	mustMkdirAll(t, filepath.Join(home, ".codex"))
	mustWriteFile(t, filepath.Join(home, ".codex", "AGENTS.override.md"), "override\n")
}

func sourceAndUntouchedTarget(t *testing.T, home string) {
	t.Helper()
	writeSource(t, home)
	mustMkdirAll(t, filepath.Join(home, ".config", "opencode"))
	mustWriteFile(t, filepath.Join(home, ".config", "opencode", "AGENTS.md"), "user file\n")
}

func writeSkills(t *testing.T, home string) {
	t.Helper()
	root := filepath.Join(home, harness.SourceDirName, "skills", "global")
	for _, name := range []string{"git-release", "pdf-tools", "synced"} {
		mustMkdirAll(t, filepath.Join(root, name))
		mustWriteFile(t, filepath.Join(root, name, "SKILL.md"), "# "+name+"\n")
	}
	mustMkdirAll(t, filepath.Join(root, "git-release", "scripts"))
	mustWriteFile(t, filepath.Join(root, "git-release", "scripts", "release.sh"), "#!/bin/sh\n")
	install(t, home, "skills/global/git-release", "skills/global/pdf-tools", "skills/global/synced")
}

func skillsWithManagedLink(t *testing.T, home string) {
	t.Helper()
	writeSkills(t, home)
	mustMkdirAll(t, filepath.Join(home, ".config", "opencode", "skills"))
	mustSymlink(t,
		filepath.Join(home, harness.SourceDirName, "skills", "global", "git-release"),
		filepath.Join(home, ".config", "opencode", "skills", "git-release"))
}

func skillsWithLinkConflict(t *testing.T, home string) {
	t.Helper()
	writeSkills(t, home)
	mustMkdirAll(t, filepath.Join(home, ".claude", "skills", "git-release"))
}

func skillsWithManagedAndConflict(t *testing.T, home string) {
	t.Helper()
	skillsWithManagedLink(t, home)
	mustMkdirAll(t, filepath.Join(home, ".claude", "skills", "pdf-tools"))
}

func TestSkillsEmptyDoesNotCreateRoot(t *testing.T) {
	home := t.TempDir()
	var stdout, stderr bytes.Buffer
	code := cli.RunWith([]string{"skills", "--list"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "No skills installed in ~/.loadout.") {
		t.Errorf("stdout = %q, want the empty-state guidance", stdout.String())
	}
	if _, err := os.Stat(filepath.Join(home, harness.SourceDirName)); !os.IsNotExist(err) {
		t.Errorf("the store was created or could not be checked: %v", err)
	}
}

func TestLaunchSkillsPlainMatchesSkillsCommand(t *testing.T) {
	home := t.TempDir()
	skillsWithManagedAndConflict(t, home)

	run := func(args []string, stdin string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := cli.RunWith(args, cli.Options{
			LookupEnv: lookupEnv(scenarioEnv(home)),
			Cwd:       home,
			Stdin:     strings.NewReader(stdin),
			Stdout:    &stdout,
			Stderr:    &stderr,
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
		}
		return stdout.String()
	}

	const menuPrefix = "What do you want to manage?\n" +
		"Choose: [1] instructions (AGENTS.global.md)  [2] skills  [q] cancel: "
	want := menuPrefix + run([]string{"skills"}, "")
	if got := run(nil, "2\n"); got != want {
		t.Errorf("launch choice 2 mismatch\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestModesDoNotRequireEachOther(t *testing.T) {
	t.Run("skills mode works without AGENTS.md", func(t *testing.T) {
		home := t.TempDir()
		writeSkills(t, home)
		var stdout, stderr bytes.Buffer
		code := cli.RunWith([]string{"skills", "--list", "--all"}, cli.Options{
			LookupEnv: lookupEnv(scenarioEnv(home)),
			Cwd:       home,
			Stdin:     strings.NewReader(""),
			Stdout:    &stdout,
			Stderr:    &stderr,
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr:\n%s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Skills in ~/.loadout") {
			t.Errorf("skills table missing:\n%s", stdout.String())
		}
		if _, err := os.Stat(filepath.Join(home, harness.SourceDirName, harness.SourceFileName)); !os.IsNotExist(err) {
			t.Errorf("instructions file was created by skills mode: %v", err)
		}
	})

	t.Run("instructions mode works without a skills root", func(t *testing.T) {
		home := t.TempDir()
		writeSource(t, home)
		var stdout, stderr bytes.Buffer
		code := cli.RunWith([]string{"--list"}, cli.Options{
			LookupEnv: lookupEnv(scenarioEnv(home)),
			Cwd:       home,
			Stdin:     strings.NewReader(""),
			Stdout:    &stdout,
			Stderr:    &stderr,
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr:\n%s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "Global instructions:") {
			t.Errorf("instructions table missing:\n%s", stdout.String())
		}
	})
}

func TestSkillsMissingItemIsAnError(t *testing.T) {
	home := t.TempDir()
	writeSkills(t, home)
	if err := os.RemoveAll(filepath.Join(home, harness.SourceDirName, "skills", "global", "pdf-tools")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := cli.RunWith([]string{"skills", "--list"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if want := "error: installed item is missing from the store: skills/global/pdf-tools\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestSkillsUseInstalledItemsFromEveryGroup(t *testing.T) {
	testenv.NeedsSymlinks(t)
	home := t.TempDir()
	writeSkills(t, home)
	goSkill := filepath.Join(home, harness.SourceDirName, "skills", "go", "go-testing")
	mustMkdirAll(t, goSkill)
	mustWriteFile(t, filepath.Join(goSkill, "SKILL.md"), "# go-testing\n")
	install(t, home, "skills/go/go-testing")
	// A hand-made skill in the store is not installed.
	manual := filepath.Join(home, harness.SourceDirName, "skills", "go", "manual")
	mustMkdirAll(t, manual)
	mustWriteFile(t, filepath.Join(manual, "SKILL.md"), "# manual\n")

	var stdout, stderr bytes.Buffer
	code := cli.RunWith([]string{"skills", "--list", "--all"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr:\n%s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "go-testing") || strings.Contains(stdout.String(), "manual") {
		t.Errorf("stdout lists the wrong skills:\n%s", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = cli.RunWith([]string{"skills", "link", "go-testing"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader("yes\n"),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	if code != 0 {
		t.Fatalf("link exit code = %d, want 0; stderr:\n%s", code, stderr.String())
	}
	if dest, err := os.Readlink(filepath.Join(home, ".claude", "skills", "go-testing")); err != nil || dest != goSkill {
		t.Errorf("claude link = %q, %v; want %s", dest, err, goSkill)
	}
}

func TestSkillsLinkConflictMakesNoChanges(t *testing.T) {
	home := t.TempDir()
	skillsWithLinkConflict(t, home)
	var stdout, stderr bytes.Buffer
	code := cli.RunWith([]string{"skills", "link", "git-release"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader("yes\n"),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "refusing to replace existing path") {
		t.Errorf("stderr = %q, want a conflict error", stderr.String())
	}
	for _, target := range []string{
		filepath.Join(home, ".config", "opencode", "skills", "git-release"),
		filepath.Join(home, ".agents", "skills", "git-release"),
		filepath.Join(home, ".pi", "agent", "skills", "git-release"),
		filepath.Join(home, ".omp", "agent", "skills", "git-release"),
		filepath.Join(home, ".hermes", "skills", "git-release"),
	} {
		if _, err := os.Lstat(target); err == nil {
			t.Errorf("a conflicting plan created %s before aborting", target)
		}
	}
}

func TestSkillsListIsReadOnly(t *testing.T) {
	home := t.TempDir()
	skillsWithManagedAndConflict(t, home)
	var stdout, stderr bytes.Buffer
	code := cli.RunWith([]string{"skills", "--list", "--all"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader(""),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stderr:\n%s", code, stderr.String())
	}
	managed := filepath.Join(home, ".config", "opencode", "skills", "git-release")
	if dest, err := os.Readlink(managed); err != nil || dest != filepath.Join(home, harness.SourceDirName, "skills", "global", "git-release") {
		t.Errorf("managed link changed: %q, %v", dest, err)
	}
	if _, err := os.Lstat(filepath.Join(home, ".agents", "skills", "git-release")); err == nil {
		t.Error("skills --list created a link")
	}
}

func TestLinkNotesErrorMakesNoChanges(t *testing.T) {
	home := t.TempDir()
	writeSource(t, home)
	codexHome := filepath.Join(home, ".codex")
	mustMkdirAll(t, codexHome)
	// A self-referential override symlink makes LinkNotes' stat fail after the
	// link plan succeeds.
	mustSymlink(t, "AGENTS.override.md", filepath.Join(codexHome, "AGENTS.override.md"))

	var stdout, stderr bytes.Buffer
	code := cli.RunWith([]string{"link"}, cli.Options{
		LookupEnv: lookupEnv(scenarioEnv(home)),
		Cwd:       home,
		Stdin:     strings.NewReader("yes\n"),
		Stdout:    &stdout,
		Stderr:    &stderr,
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout.String(), stderr.String())
	}
	for _, target := range []string{
		filepath.Join(home, ".config", "opencode", "AGENTS.md"),
		filepath.Join(home, ".codex", "AGENTS.md"),
		filepath.Join(home, ".pi", "agent", "AGENTS.md"),
		filepath.Join(home, ".omp", "agent", "AGENTS.md"),
		filepath.Join(home, ".hermes", "AGENTS.md"),
		filepath.Join(home, ".claude", "CLAUDE.md"),
	} {
		if _, err := os.Lstat(target); err == nil {
			t.Errorf("the note lookup error created %s before aborting", target)
		}
	}
}

func assertGolden(t *testing.T, name, got, home string) {
	t.Helper()
	if *updateGolden {
		if err := os.WriteFile(filepath.Join("testdata", name), []byte(strings.ReplaceAll(got, home, "{{HOME}}")), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	want := string(data)
	if home != "" {
		got = strings.ReplaceAll(got, home, "{{HOME}}")
	}
	if runtime.GOOS == "windows" {
		got = strings.ReplaceAll(got, `\`, "/")
	}
	if got != want {
		t.Errorf("%s mismatch\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func readGoldenExit(t *testing.T, name string, got int) int {
	t.Helper()
	if *updateGolden {
		path := filepath.Join("testdata", name+".exit")
		if err := os.WriteFile(path, []byte(strconv.Itoa(got)), 0o644); err != nil {
			t.Fatal(err)
		}
		return got
	}
	data, err := os.ReadFile(filepath.Join("testdata", name+".exit"))
	if err != nil {
		t.Fatal(err)
	}
	value, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func mustMkdirAll(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

func mustWriteFile(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustSymlink(t *testing.T, target, link string) {
	t.Helper()
	testenv.Symlink(t, target, link)
}
