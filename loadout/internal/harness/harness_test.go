package harness

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

func lookupFrom(env map[string]string) LookupEnv {
	return func(key string) (string, bool) {
		value, ok := env[key]
		return value, ok
	}
}

func harnessByID(t *testing.T, ctx Context, id string) Harness {
	t.Helper()
	for _, h := range ctx.Harnesses {
		if h.ID == id {
			return h
		}
	}
	t.Fatalf("harness %q not found", id)
	return Harness{}
}

func TestBuildContextRequiresHome(t *testing.T) {
	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{name: "unset", env: map[string]string{}, wantErr: "HOME must be set"},
		{name: "empty", env: map[string]string{"HOME": ""}, wantErr: "HOME must be set"},
		{name: "relative", env: map[string]string{"HOME": "relative/path"}, wantErr: "HOME must be an absolute path"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := BuildContext(lookupFrom(tc.env), testenv.Path("/work"), "")
			if err == nil || err.Error() != tc.wantErr {
				t.Fatalf("BuildContext error = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestBuildContextDefaultPaths(t *testing.T) {
	ctx, err := BuildContext(lookupFrom(map[string]string{"HOME": testenv.Path("/home/user")}), testenv.Path("/work"), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}

	if ctx.Home != testenv.Path("/home/user") {
		t.Errorf("Home = %q", ctx.Home)
	}
	if ctx.SourceFile != testenv.Path("/home/user/.loadout/AGENTS.global.md") {
		t.Errorf("SourceFile = %q", ctx.SourceFile)
	}
	if ctx.CodexHome != testenv.Path("/home/user/.codex") {
		t.Errorf("CodexHome = %q", ctx.CodexHome)
	}

	wantTargets := map[string]string{
		"opencode":    testenv.Path("/home/user/.config/opencode/AGENTS.md"),
		"codex":       testenv.Path("/home/user/.codex/AGENTS.md"),
		"pi":          testenv.Path("/home/user/.pi/agent/AGENTS.md"),
		"omp":         testenv.Path("/home/user/.omp/agent/AGENTS.md"),
		"hermes":      testenv.Path("/home/user/.hermes/AGENTS.md"),
		"claude":      testenv.Path("/home/user/.claude/CLAUDE.md"),
		"cursor":      "",
		"muse":        testenv.Path("/home/user/.config/muse/AGENTS.md"),
		"grok":        testenv.Path("/home/user/.grok/AGENTS.md"),
		"antigravity": testenv.Path("/home/user/.gemini/AGENTS.md"),
	}
	wantOrder := []string{"claude", "codex", "cursor", "opencode", "pi", "omp", "grok", "hermes", "muse", "antigravity"}
	if len(ctx.Harnesses) != len(wantOrder) {
		t.Fatalf("len(Harnesses) = %d, want %d", len(ctx.Harnesses), len(wantOrder))
	}
	for i, id := range wantOrder {
		h := ctx.Harnesses[i]
		if h.ID != id {
			t.Errorf("Harnesses[%d].ID = %q, want %q", i, h.ID, id)
		}
		if h.Target != wantTargets[id] {
			t.Errorf("%s target = %q, want %q", id, h.Target, wantTargets[id])
		}
	}

	omp := harnessByID(t, ctx, "omp")
	if got, want := strings.Join(omp.Executables, ","), "omp,oh-my-pi"; got != want {
		t.Errorf("omp executables = %q, want %q", got, want)
	}
	if got, want := strings.Join(omp.InstallDirs, ","), testenv.Path("/home/user/.omp/agent")+","+testenv.Path("/home/user/.omp"); got != want {
		t.Errorf("omp install dirs = %q, want %q", got, want)
	}
	opencode := harnessByID(t, ctx, "opencode")
	if got, want := strings.Join(opencode.InstallDirs, ","), testenv.Path("/home/user/.config/opencode"); got != want {
		t.Errorf("opencode install dirs = %q, want %q", got, want)
	}
}

func TestBuildContextRelativeEnvResolved(t *testing.T) {
	env := map[string]string{
		"HOME":                testenv.Path("/home/user"),
		"CODEX_HOME":          "rel-codex",
		"HERMES_HOME":         "rel-hermes",
		"PI_CODING_AGENT_DIR": "rel-agent",
		"PI_CONFIG_DIR":       "rel-config",
	}
	ctx, err := BuildContext(lookupFrom(env), testenv.Path("/work/dir"), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}

	if ctx.CodexHome != testenv.Path("/work/dir/rel-codex") {
		t.Errorf("CodexHome = %q", ctx.CodexHome)
	}
	if got := harnessByID(t, ctx, "codex").Target; got != testenv.Path("/work/dir/rel-codex/AGENTS.md") {
		t.Errorf("codex target = %q", got)
	}
	if got := harnessByID(t, ctx, "hermes").Target; got != testenv.Path("/work/dir/rel-hermes/AGENTS.md") {
		t.Errorf("hermes target = %q", got)
	}
	// PI_CODING_AGENT_DIR resolves against the CWD; PI_CONFIG_DIR against HOME.
	if got := harnessByID(t, ctx, "omp").Target; got != testenv.Path("/work/dir/rel-agent/AGENTS.md") {
		t.Errorf("omp target = %q", got)
	}
	if got, want := strings.Join(harnessByID(t, ctx, "omp").InstallDirs, ","), testenv.Path("/work/dir/rel-agent")+","+testenv.Path("/home/user/rel-config"); got != want {
		t.Errorf("omp install dirs = %q, want %q", got, want)
	}
}

func TestBuildContextAbsoluteEnvKept(t *testing.T) {
	env := map[string]string{
		"HOME":                testenv.Path("/home/user"),
		"CODEX_HOME":          testenv.Path("/abs/codex/"),
		"HERMES_HOME":         testenv.Path("/abs/hermes"),
		"PI_CONFIG_DIR":       testenv.Path("/abs/config"),
		"PI_CODING_AGENT_DIR": testenv.Path("/abs/agent"),
	}
	ctx, err := BuildContext(lookupFrom(env), testenv.Path("/work"), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if ctx.CodexHome != testenv.Path("/abs/codex") {
		t.Errorf("CodexHome = %q", ctx.CodexHome)
	}
	if got := harnessByID(t, ctx, "omp").Target; got != testenv.Path("/abs/agent/AGENTS.md") {
		t.Errorf("omp target = %q", got)
	}
	if got := harnessByID(t, ctx, "hermes").Target; got != testenv.Path("/abs/hermes/AGENTS.md") {
		t.Errorf("hermes target = %q", got)
	}
}

func TestBuildContextOmpProfile(t *testing.T) {
	cases := []struct {
		name      string
		env       map[string]string
		wantAgent string
	}{
		{
			name:      "PI_PROFILE selects a profile",
			env:       map[string]string{"PI_PROFILE": "work"},
			wantAgent: testenv.Path("/home/user/.omp/profiles/work/agent"),
		},
		{
			name:      "OMP_PROFILE wins over PI_PROFILE",
			env:       map[string]string{"OMP_PROFILE": "omp-prof", "PI_PROFILE": "pi-prof"},
			wantAgent: testenv.Path("/home/user/.omp/profiles/omp-prof/agent"),
		},
		{
			name:      "present but empty OMP_PROFILE beats PI_PROFILE",
			env:       map[string]string{"OMP_PROFILE": "", "PI_PROFILE": "pi-prof", "PI_CODING_AGENT_DIR": "pa"},
			wantAgent: testenv.Path("/work/pa"),
		},
		{
			name:      "empty OMP_PROFILE without other settings falls back to the default agent dir",
			env:       map[string]string{"OMP_PROFILE": "", "PI_PROFILE": "pi-prof"},
			wantAgent: testenv.Path("/home/user/.omp/agent"),
		},
		{
			name:      "profile wins over PI_CODING_AGENT_DIR",
			env:       map[string]string{"OMP_PROFILE": "prof", "PI_CODING_AGENT_DIR": "pa"},
			wantAgent: testenv.Path("/home/user/.omp/profiles/prof/agent"),
		},
		{
			name:      "empty PI_CODING_AGENT_DIR falls back to the default agent dir",
			env:       map[string]string{"PI_CODING_AGENT_DIR": ""},
			wantAgent: testenv.Path("/home/user/.omp/agent"),
		},
		{
			name:      "profile directories follow a custom PI_CONFIG_DIR",
			env:       map[string]string{"PI_CONFIG_DIR": "cfg", "PI_PROFILE": "work"},
			wantAgent: testenv.Path("/home/user/cfg/profiles/work/agent"),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{"HOME": testenv.Path("/home/user")}
			for key, value := range tc.env {
				env[key] = value
			}
			ctx, err := BuildContext(lookupFrom(env), testenv.Path("/work"), "")
			if err != nil {
				t.Fatalf("BuildContext: %v", err)
			}
			if got := harnessByID(t, ctx, "omp").Target; got != filepath.Join(tc.wantAgent, "AGENTS.md") {
				t.Errorf("omp target = %q, want %q", got, filepath.Join(tc.wantAgent, "AGENTS.md"))
			}
		})
	}
}

func TestDisplayPath(t *testing.T) {
	home := testenv.Path("/Users/johnny")
	cases := []struct {
		path string
		want string
	}{
		{path: testenv.Path("/Users/johnny"), want: "~"},
		{path: testenv.Path("/Users/johnny/"), want: "~"},
		{path: testenv.Path("/Users/johnny/.config/opencode/AGENTS.md"), want: "~/.config/opencode/AGENTS.md"},
		{path: testenv.Path("/Users/johnny2"), want: testenv.Path("/Users/johnny2")},
		{path: testenv.Path("/Users"), want: testenv.Path("/Users")},
		{path: testenv.Path("/etc/hosts"), want: testenv.Path("/etc/hosts")},
	}
	for _, tc := range cases {
		if got := DisplayPath(tc.path, home); got != tc.want {
			t.Errorf("DisplayPath(%q) = %q, want %q", tc.path, got, tc.want)
		}
	}
}

func TestTargetState(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.md")
	if err := os.WriteFile(source, []byte("shared"), 0o644); err != nil {
		t.Fatal(err)
	}

	writeFile := func(name string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	symlink := func(target, name string) string {
		path := filepath.Join(dir, name)
		testenv.Symlink(t, target, path)
		return path
	}
	symlinkIn := func(target, name string) string {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		testenv.Symlink(t, target, path)
		return path
	}

	// Build the path by hand: filepath.Join would clean away the "." and ".."
	// segments this case is meant to exercise.
	sep := string(filepath.Separator)
	dotted := dir + sep + "nested" + sep + ".." + sep + "." + sep + "source.md"

	cases := []struct {
		name   string
		target string
		want   State
	}{
		{name: "absent", target: filepath.Join(dir, "missing"), want: Absent},
		{name: "managed", target: symlink(source, "managed"), want: Managed},
		{name: "unrelated symlink", target: symlink(testenv.Path("/elsewhere/file"), "unrelated"), want: Symlink},
		{name: "relative symlink", target: symlink("other", "relative"), want: Symlink},
		{name: "relative managed symlink", target: symlink("source.md", "relative-managed"), want: Managed},
		{name: "relative managed symlink from a subdirectory", target: symlinkIn("../source.md", "nested/relative-managed"), want: Managed},
		{name: "relative symlink to a different file", target: symlinkIn("../other.md", "nested/relative-other"), want: Symlink},
		{name: "managed symlink with dot segments", target: symlink(dotted, "dotted"), want: Managed},
		{name: "regular file", target: writeFile("file.md"), want: Path},
	}
	subdir := filepath.Join(dir, "subdir")
	if err := os.Mkdir(subdir, 0o755); err != nil {
		t.Fatal(err)
	}
	cases = append(cases, struct {
		name   string
		target string
		want   State
	}{name: "directory", target: subdir, want: Path})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := TargetState(tc.target, source)
			if err != nil {
				t.Fatalf("TargetState: %v", err)
			}
			if got != tc.want {
				t.Errorf("TargetState = %q, want %q", got, tc.want)
			}
		})
	}

	t.Run("dangling symlink to the source path is still managed", func(t *testing.T) {
		goneSource := filepath.Join(dir, "gone.md")
		link := symlink(goneSource, "dangling-managed")
		got, err := TargetState(link, goneSource)
		if err != nil {
			t.Fatalf("TargetState: %v", err)
		}
		if got != Managed {
			t.Errorf("TargetState = %q, want %q", got, Managed)
		}
	})
}

func TestSourceFileExists(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(path, contents string) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("missing", func(t *testing.T) {
		ctx := Context{SourceFile: filepath.Join(dir, "missing", "AGENTS.md")}
		exists, err := SourceFileExists(ctx)
		if err != nil || exists {
			t.Fatalf("SourceFileExists = %v, %v; want false, nil", exists, err)
		}
	})

	t.Run("not found below a file", func(t *testing.T) {
		file := filepath.Join(dir, "plain-file")
		writeFile(file, "x")
		ctx := Context{SourceFile: filepath.Join(file, "AGENTS.md")}
		exists, err := SourceFileExists(ctx)
		if err != nil || exists {
			t.Fatalf("SourceFileExists = %v, %v; want false, nil", exists, err)
		}
	})

	t.Run("regular file", func(t *testing.T) {
		path := filepath.Join(dir, "regular", "AGENTS.md")
		writeFile(path, "shared")
		ctx := Context{SourceFile: path}
		exists, err := SourceFileExists(ctx)
		if err != nil || !exists {
			t.Fatalf("SourceFileExists = %v, %v; want true, nil", exists, err)
		}
	})

	t.Run("symlink to a file", func(t *testing.T) {
		real := filepath.Join(dir, "real", "AGENTS.md")
		writeFile(real, "shared")
		link := filepath.Join(dir, "linked", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		testenv.Symlink(t, real, link)
		ctx := Context{SourceFile: link}
		exists, err := SourceFileExists(ctx)
		if err != nil || !exists {
			t.Fatalf("SourceFileExists = %v, %v; want true, nil", exists, err)
		}
	})

	t.Run("broken symlink", func(t *testing.T) {
		link := filepath.Join(dir, "broken", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		testenv.Symlink(t, filepath.Join(dir, "gone.md"), link)
		ctx := Context{SourceFile: link}
		_, err := SourceFileExists(ctx)
		want := "canonical instructions path is a broken symlink: " + link + "; no changes made"
		if err == nil || err.Error() != want {
			t.Fatalf("SourceFileExists error = %v, want %q", err, want)
		}
	})

	t.Run("symlink to a directory", func(t *testing.T) {
		sub := filepath.Join(dir, "sub")
		if err := os.Mkdir(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "dir-link", "AGENTS.md")
		if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
			t.Fatal(err)
		}
		testenv.Symlink(t, sub, link)
		ctx := Context{SourceFile: link}
		_, err := SourceFileExists(ctx)
		want := "canonical instructions path is not a regular file: " + link + "; no changes made"
		if err == nil || err.Error() != want {
			t.Fatalf("SourceFileExists error = %v, want %q", err, want)
		}
	})

	t.Run("directory at the source path", func(t *testing.T) {
		path := filepath.Join(dir, "dir-source", "AGENTS.md")
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		ctx := Context{SourceFile: path}
		_, err := SourceFileExists(ctx)
		want := "canonical instructions path is not a regular file: " + path + "; no changes made"
		if err == nil || err.Error() != want {
			t.Fatalf("SourceFileExists error = %v, want %q", err, want)
		}
	})
}

func TestAssertSourceFile(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, ".loadout", "AGENTS.global.md")
	ctx := Context{SourceFile: source}

	err := AssertSourceFile(ctx)
	want := "missing canonical instructions file: " + source + "; no changes made"
	if err == nil || err.Error() != want {
		t.Fatalf("AssertSourceFile error = %v, want %q", err, want)
	}

	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := AssertSourceFile(ctx); err != nil {
		t.Fatalf("AssertSourceFile: %v", err)
	}
}

func TestHasExecutable(t *testing.T) {
	dir := t.TempDir()
	writeExec := func(path string, mode os.FileMode) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), mode); err != nil {
			t.Fatal(err)
		}
	}
	// The extension makes a file executable on Windows, and the mode elsewhere.
	ext := ""
	if runtime.GOOS == "windows" {
		ext = ".cmd"
	}
	writeExec(filepath.Join(dir, "tool"+ext), 0o755)
	writeExec(filepath.Join(dir, "noexec"), 0o644)
	writeExec(filepath.Join(dir, "bin", "nested"+ext), 0o755)
	if err := os.Mkdir(filepath.Join(dir, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name       string
		executable string
		searchPath string
		want       bool
	}{
		{name: "executable found", executable: "tool", searchPath: dir, want: true},
		{name: "not executable", executable: "noexec", searchPath: dir, want: false},
		{name: "directory is not executable file", executable: "adir", searchPath: dir, want: false},
		{name: "missing", executable: "missing", searchPath: dir, want: false},
		{name: "later entry matches", executable: "tool", searchPath: "/nonexistent" + string(filepath.ListSeparator) + dir, want: true},
		{name: "not on path", executable: "tool", searchPath: "/nonexistent", want: false},
		{name: "empty PATH searches cwd", executable: "tool", searchPath: "", want: true},
		{name: "empty entry searches cwd", executable: "tool", searchPath: string(filepath.ListSeparator), want: true},
		{name: "relative entry resolves against cwd", executable: "nested", searchPath: "bin", want: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HasExecutable(tc.executable, tc.searchPath, dir); got != tc.want {
				t.Errorf("HasExecutable(%q, %q) = %v, want %v", tc.executable, tc.searchPath, got, tc.want)
			}
		})
	}
}

func TestHasExecutableFollowsSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows finds executables by extension")
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "tool"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.Symlink(t, filepath.Join(dir, "tool"), filepath.Join(dir, "alias"))
	if !HasExecutable("alias", dir, dir) {
		t.Error("HasExecutable did not follow the symlink")
	}
}

func TestIsInstalled(t *testing.T) {
	home := t.TempDir()
	cwd := t.TempDir()
	ctx, err := BuildContext(lookupFrom(map[string]string{"HOME": home, "PATH": ""}), cwd, "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	source := ctx.SourceFile
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	t.Run("nothing installed", func(t *testing.T) {
		h := Harness{ID: "none"}
		installed, err := IsInstalled(h, ctx)
		if err != nil || installed {
			t.Fatalf("IsInstalled = %v, %v; want false, nil", installed, err)
		}
	})

	t.Run("managed target", func(t *testing.T) {
		target := filepath.Join(t.TempDir(), "AGENTS.md")
		testenv.Symlink(t, source, target)
		h := Harness{ID: "managed", Target: target}
		installed, err := IsInstalled(h, ctx)
		if err != nil || !installed {
			t.Fatalf("IsInstalled = %v, %v; want true, nil", installed, err)
		}
	})

	t.Run("executable on PATH", func(t *testing.T) {
		bin := t.TempDir()
		name := "tool"
		if runtime.GOOS == "windows" {
			name = "tool.exe"
		}
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		pathCtx, err := BuildContext(lookupFrom(map[string]string{"HOME": home, "PATH": bin}), cwd, "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		h := Harness{ID: "exe", Executables: []string{"tool"}}
		installed, err := IsInstalled(h, pathCtx)
		if err != nil || !installed {
			t.Fatalf("IsInstalled = %v, %v; want true, nil", installed, err)
		}
	})

	t.Run("install directory exists", func(t *testing.T) {
		dir := t.TempDir()
		h := Harness{ID: "dir", InstallDirs: []string{dir}}
		installed, err := IsInstalled(h, ctx)
		if err != nil || !installed {
			t.Fatalf("IsInstalled = %v, %v; want true, nil", installed, err)
		}
	})
}

func TestVisible(t *testing.T) {
	home := t.TempDir()
	ctx, err := BuildContext(lookupFrom(map[string]string{"HOME": home, "PATH": ""}), t.TempDir(), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".config", "opencode"), 0o755); err != nil {
		t.Fatal(err)
	}

	visible, err := Visible(ctx, false)
	if err != nil {
		t.Fatalf("Visible: %v", err)
	}
	if len(visible) != 1 || visible[0].ID != "opencode" {
		t.Fatalf("Visible = %v, want only opencode", visible)
	}

	all, err := Visible(ctx, true)
	if err != nil {
		t.Fatalf("Visible: %v", err)
	}
	if len(all) != len(WithInstructions(ctx.Harnesses)) {
		t.Fatalf("Visible(all) = %d harnesses, want %d", len(all), len(WithInstructions(ctx.Harnesses)))
	}
	for _, h := range all {
		if !h.HasInstructions() {
			t.Errorf("Visible(all) includes %s without an instructions target", h.ID)
		}
	}
}

func TestCursorIsSkillsOnly(t *testing.T) {
	ctx, err := BuildContext(lookupFrom(map[string]string{"HOME": testenv.Path("/home/user")}), testenv.Path("/work"), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	cursor := harnessByID(t, ctx, "cursor")
	if cursor.HasInstructions() {
		t.Errorf("cursor target = %q, want no global instructions target", cursor.Target)
	}
	if got, want := cursor.SkillsDir, testenv.Path("/home/user/.cursor/skills"); got != want {
		t.Errorf("cursor SkillsDir = %q, want %q", got, want)
	}
}

func TestBuildContextStore(t *testing.T) {
	env := lookupFrom(map[string]string{"HOME": testenv.Path("/home/user")})

	ctx, err := BuildContext(env, testenv.Path("/work"), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if ctx.Store != testenv.Path("/home/user/.loadout") {
		t.Errorf("default Store = %q", ctx.Store)
	}

	ctx, err = BuildContext(env, testenv.Path("/work"), testenv.Path("/srv/agents/"))
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if ctx.Store != testenv.Path("/srv/agents") {
		t.Errorf("Store = %q", ctx.Store)
	}
	if ctx.SourceFile != testenv.Path("/srv/agents/AGENTS.global.md") {
		t.Errorf("SourceFile = %q", ctx.SourceFile)
	}

	if _, err := BuildContext(env, testenv.Path("/work"), "relative"); err == nil || err.Error() != "store must be an absolute path: relative" {
		t.Errorf("relative store error = %v", err)
	}
}

func TestWithCopy(t *testing.T) {
	home := t.TempDir()
	ctx, err := BuildContext(lookupFrom(map[string]string{"HOME": home}), home, filepath.Join(home, ".loadout"))
	if err != nil {
		t.Fatal(err)
	}
	if ctx, err = ctx.WithCopy(testenv.LinkModes(IDs(ctx.Harnesses))); err != nil {
		t.Fatal(err)
	}
	if !harnessByID(t, ctx, "antigravity").Copy {
		t.Fatal("antigravity should copy by default")
	}
	if harnessByID(t, ctx, "claude").Copy {
		t.Fatal("claude should link by default")
	}

	next, err := ctx.WithCopy(map[string]bool{"antigravity": false, "claude": true})
	if err != nil {
		t.Fatal(err)
	}
	if harnessByID(t, next, "antigravity").Copy || !harnessByID(t, next, "claude").Copy {
		t.Error("overrides were not applied")
	}
	if !harnessByID(t, ctx, "antigravity").Copy || harnessByID(t, ctx, "claude").Copy {
		t.Error("WithCopy changed the original context")
	}

	if _, err := ctx.WithCopy(map[string]bool{"nope": true}); err == nil || !strings.Contains(err.Error(), `unknown harness "nope"`) {
		t.Errorf("unknown harness error = %v", err)
	}
}
