package harness

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

func TestBuildContextSkillsPaths(t *testing.T) {
	ctx, err := BuildContext(lookupFrom(map[string]string{"HOME": testenv.Path("/home/user")}), testenv.Path("/work"), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	want := map[string]string{
		"opencode":    testenv.Path("/home/user/.config/opencode/skills"),
		"codex":       testenv.Path("/home/user/.agents/skills"),
		"pi":          testenv.Path("/home/user/.pi/agent/skills"),
		"omp":         testenv.Path("/home/user/.omp/agent/skills"),
		"hermes":      testenv.Path("/home/user/.hermes/skills"),
		"claude":      testenv.Path("/home/user/.claude/skills"),
		"cursor":      testenv.Path("/home/user/.cursor/skills"),
		"muse":        testenv.Path("/home/user/.config/muse/skills"),
		"grok":        testenv.Path("/home/user/.grok/skills"),
		"antigravity": testenv.Path("/home/user/.gemini/config/skills"),
	}
	for id, wantDir := range want {
		if got := harnessByID(t, ctx, id).SkillsDir; got != wantDir {
			t.Errorf("%s SkillsDir = %q, want %q", id, got, wantDir)
		}
	}
}

func TestSkillsPathsFollowEnvironmentOverrides(t *testing.T) {
	t.Run("Codex skills ignore CODEX_HOME", func(t *testing.T) {
		env := map[string]string{
			"HOME":        testenv.Path("/home/user"),
			"CODEX_HOME":  testenv.Path("/custom/codex"),
			"HERMES_HOME": testenv.Path("/custom/hermes"),
		}
		ctx, err := BuildContext(lookupFrom(env), testenv.Path("/work"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		codex := harnessByID(t, ctx, "codex")
		if codex.Target != testenv.Path("/custom/codex/AGENTS.md") {
			t.Errorf("codex target = %q, want the CODEX_HOME instructions target", codex.Target)
		}
		if codex.SkillsDir != testenv.Path("/home/user/.agents/skills") {
			t.Errorf("codex SkillsDir = %q, want ~/.agents/skills", codex.SkillsDir)
		}
		if got := harnessByID(t, ctx, "hermes").SkillsDir; got != testenv.Path("/custom/hermes/skills") {
			t.Errorf("hermes SkillsDir = %q", got)
		}
	})

	t.Run("relative HERMES_HOME resolves against cwd", func(t *testing.T) {
		env := map[string]string{"HOME": testenv.Path("/home/user"), "HERMES_HOME": "rel-hermes"}
		ctx, err := BuildContext(lookupFrom(env), testenv.Path("/work/dir"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if got := harnessByID(t, ctx, "hermes").SkillsDir; got != testenv.Path("/work/dir/rel-hermes/skills") {
			t.Errorf("hermes SkillsDir = %q", got)
		}
	})

	t.Run("absolute overrides are kept", func(t *testing.T) {
		env := map[string]string{
			"HOME":                testenv.Path("/home/user"),
			"HERMES_HOME":         testenv.Path("/abs/hermes/"),
			"PI_CONFIG_DIR":       testenv.Path("/abs/config"),
			"PI_PROFILE":          "work",
			"PI_CODING_AGENT_DIR": testenv.Path("/abs/agent"),
		}
		ctx, err := BuildContext(lookupFrom(env), testenv.Path("/work"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if got := harnessByID(t, ctx, "hermes").SkillsDir; got != testenv.Path("/abs/hermes/skills") {
			t.Errorf("hermes SkillsDir = %q", got)
		}
		if got := harnessByID(t, ctx, "omp").SkillsDir; got != testenv.Path("/abs/config/profiles/work/agent/skills") {
			t.Errorf("OMP profile SkillsDir = %q", got)
		}

		env = map[string]string{"HOME": testenv.Path("/home/user"), "PI_CODING_AGENT_DIR": testenv.Path("/abs/agent")}
		ctx, err = BuildContext(lookupFrom(env), testenv.Path("/work"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if got := harnessByID(t, ctx, "omp").SkillsDir; got != testenv.Path("/abs/agent/skills") {
			t.Errorf("OMP agent SkillsDir = %q", got)
		}
	})

	t.Run("OMP profiles and agent dirs apply to skills", func(t *testing.T) {
		env := map[string]string{"HOME": testenv.Path("/home/user"), "PI_PROFILE": "work"}
		ctx, err := BuildContext(lookupFrom(env), testenv.Path("/work"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if got := harnessByID(t, ctx, "omp").SkillsDir; got != testenv.Path("/home/user/.omp/profiles/work/agent/skills") {
			t.Errorf("OMP profile SkillsDir = %q", got)
		}

		env = map[string]string{"HOME": testenv.Path("/home/user"), "PI_CODING_AGENT_DIR": "rel-agent"}
		ctx, err = BuildContext(lookupFrom(env), testenv.Path("/work"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if got := harnessByID(t, ctx, "omp").SkillsDir; got != testenv.Path("/work/rel-agent/skills") {
			t.Errorf("OMP agent SkillsDir = %q", got)
		}
	})
}

func TestMuseFollowsXDGConfigHome(t *testing.T) {
	t.Run("absolute XDG_CONFIG_HOME", func(t *testing.T) {
		ctx, err := BuildContext(lookupFrom(map[string]string{
			"HOME":            testenv.Path("/home/user"),
			"XDG_CONFIG_HOME": testenv.Path("/custom/config"),
		}), testenv.Path("/work"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		muse := harnessByID(t, ctx, "muse")
		if got, want := muse.Target, testenv.Path("/custom/config/muse/AGENTS.md"); got != want {
			t.Errorf("muse target = %q, want %q", got, want)
		}
		if got, want := muse.SkillsDir, testenv.Path("/custom/config/muse/skills"); got != want {
			t.Errorf("muse SkillsDir = %q, want %q", got, want)
		}
	})

	t.Run("relative XDG_CONFIG_HOME is ignored", func(t *testing.T) {
		ctx, err := BuildContext(lookupFrom(map[string]string{
			"HOME":            testenv.Path("/home/user"),
			"XDG_CONFIG_HOME": "relative/config",
		}), testenv.Path("/work"), "")
		if err != nil {
			t.Fatalf("BuildContext: %v", err)
		}
		if got, want := harnessByID(t, ctx, "muse").Target, testenv.Path("/home/user/.config/muse/AGENTS.md"); got != want {
			t.Errorf("muse target = %q, want %q", got, want)
		}
	})
}

func TestVisibleSkillsShowsInstalledHarnessesOnly(t *testing.T) {
	home := t.TempDir()
	ctx, err := BuildContext(lookupFrom(map[string]string{"HOME": home, "PATH": ""}), t.TempDir(), "")
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	// A managed skill link alone does not make a harness visible.
	source := filepath.Join(ctx.Store, "skills", "global", "git-release")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	codexSkills := filepath.Join(home, ".agents", "skills")
	if err := os.MkdirAll(codexSkills, 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.Symlink(t, source, filepath.Join(codexSkills, "git-release"))

	visible, err := VisibleSkills(ctx, false)
	if err != nil {
		t.Fatalf("VisibleSkills: %v", err)
	}
	if len(visible) != 0 {
		t.Fatalf("VisibleSkills = %v, want none", visible)
	}

	all, err := VisibleSkills(ctx, true)
	if err != nil {
		t.Fatalf("VisibleSkills(all): %v", err)
	}
	if len(all) != len(ctx.Harnesses) {
		t.Fatalf("VisibleSkills(all) = %d harnesses, want %d", len(all), len(ctx.Harnesses))
	}
}

func TestSkillUnavailableReason(t *testing.T) {
	claude := Harness{ID: "claude"}
	for _, name := range []string{"synced", "Synced", "SYNCED", "anthropic-skills", "anthropic-skills:pdf", "Anthropic-Skills:X"} {
		if got := SkillUnavailableReason(claude, name); got == "" {
			t.Errorf("SkillUnavailableReason(claude, %q) = empty, want a reason", name)
		}
	}
	for _, name := range []string{"git-release", "synced-tools", "anthropic"} {
		if got := SkillUnavailableReason(claude, name); got != "" {
			t.Errorf("SkillUnavailableReason(claude, %q) = %q, want empty", name, got)
		}
	}
	if got := SkillUnavailableReason(Harness{ID: "opencode"}, "synced"); got != "" {
		t.Errorf("opencode reason = %q, want empty", got)
	}
}
