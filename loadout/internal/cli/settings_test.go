package cli

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

func settingsState(t *testing.T, flags sourceFlags) *tuiState {
	t.Helper()
	home := t.TempDir()
	env := map[string]string{"HOME": home, "PATH": "/nonexistent"}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	ctx, err := harness.BuildContext(lookup, home, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(ctx.Store, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ctx.SourceFile, []byte("# instructions\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &tuiState{
		ctx:        ctx,
		cfg:        config.Config{Repo: config.DefaultRepo},
		configPath: config.Path(filepath.Join(home, ".config")),
		opts:       Options{LookupEnv: lookup, Cwd: home},
		flags:      flags,
	}
}

func TestExpandStorePath(t *testing.T) {
	for in, want := range map[string]string{
		"~":                                     testenv.Path("/home/me"),
		"~/store":                               testenv.Path("/home/me/store"),
		" " + testenv.Path("/abs/store/") + " ": testenv.Path("/abs/store"),
	} {
		got, err := expandStorePath(in, testenv.Path("/home/me"))
		if err != nil || got != want {
			t.Errorf("expandStorePath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for in, want := range map[string]string{
		"":         "enter a store path",
		"store":    "must be absolute or start with ~/",
		"~me/path": "must be absolute or start with ~/",
	} {
		if _, err := expandStorePath(in, testenv.Path("/home/me")); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("expandStorePath(%q) error = %v, want %q", in, err, want)
		}
	}
}

func TestSettingsFlow(t *testing.T) {
	s := settingsState(t, sourceFlags{})
	flow := s.settingsFlow()
	if flow.Store != "~/.loadout" || flow.Repo != config.DefaultRepo || flow.ConfigPath != "~/.config/loadout/config.json" {
		t.Errorf("flow = %+v", flow)
	}
	if flow.Warning != "" || flow.Note != "" || flow.Where != config.DefaultRepo {
		t.Errorf("warning = %q, note = %q, where = %q", flow.Warning, flow.Note, flow.Where)
	}

	if err := os.Mkdir(filepath.Join(s.ctx.Store, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	s.flags = sourceFlags{hasRepo: true, repo: "you/agents@dev"}
	flow = s.settingsFlow()
	if flow.Warning != "~/.loadout is a git clone. Choose a different store path." {
		t.Errorf("warning = %q", flow.Warning)
	}
	if flow.Note != "This run uses --repo you/agents@dev; the saved repo applies to later runs." || flow.Where != "you/agents@dev" {
		t.Errorf("note = %q, where = %q", flow.Note, flow.Where)
	}

	s.flags = sourceFlags{hasSource: true, source: "."}
	if flow = s.settingsFlow(); flow.Where != "" || !strings.HasPrefix(flow.Note, "This run uses --source .;") {
		t.Errorf("note = %q, where = %q", flow.Note, flow.Where)
	}
}

func TestSettingsStoreReview(t *testing.T) {
	s := settingsState(t, sourceFlags{})
	old := s.ctx.Store

	if _, ok, err := s.settingsFlow().Review(ui.SettingStore, "~/.loadout"); ok || err != nil {
		t.Errorf("unchanged path: ok = %v, err = %v", ok, err)
	}
	if _, _, err := s.settingsFlow().Review(ui.SettingStore, "~/.loadout/inner"); err == nil {
		t.Error("a path inside the store was accepted")
	}

	review, ok, err := s.settingsFlow().Review(ui.SettingStore, "~/stores/agents")
	if err != nil || !ok {
		t.Fatalf("review: ok = %v, err = %v", ok, err)
	}
	if !strings.Contains(review.Text, "Move the store: ~/.loadout → ~/stores/agents") {
		t.Errorf("review text:\n%s", review.Text)
	}
	var out bytes.Buffer
	if err := review.Apply(&out, &out); err != nil {
		t.Fatalf("apply: %v\n%s", err, out.String())
	}
	to := filepath.Join(s.ctx.Home, "stores", "agents")
	if s.ctx.Store != to || s.ctx.SourceFile != filepath.Join(to, harness.SourceFileName) || s.cfg.Store != to {
		t.Errorf("state not updated: store %s, cfg %+v", s.ctx.Store, s.cfg)
	}
	saved, err := config.Load(s.configPath)
	if err != nil || saved.Store != to || saved.Repo != config.DefaultRepo {
		t.Errorf("saved config = %+v, %v", saved, err)
	}
	if _, err := os.Lstat(old); !os.IsNotExist(err) {
		t.Errorf("old store still exists: %v", err)
	}
}

func TestSettingsRepoReview(t *testing.T) {
	s := settingsState(t, sourceFlags{})
	if _, ok, err := s.settingsFlow().Review(ui.SettingRepo, "johnnymayodev/loadout"); ok || err != nil {
		t.Errorf("same repo without @main: ok = %v, err = %v", ok, err)
	}
	if _, _, err := s.settingsFlow().Review(ui.SettingRepo, "not a repo"); err == nil || !strings.Contains(err.Error(), "want owner/name[@ref]") {
		t.Errorf("invalid repo error = %v", err)
	}

	review, ok, err := s.settingsFlow().Review(ui.SettingRepo, " you/agents ")
	if err != nil || !ok {
		t.Fatalf("review: ok = %v, err = %v", ok, err)
	}
	want := "Settings plan:\n  Repo: johnnymayodev/loadout@main → you/agents@main\n  Save the repo in ~/.config/loadout/config.json"
	if review.Text != want {
		t.Errorf("review text:\n%s\nwant:\n%s", review.Text, want)
	}
	var out bytes.Buffer
	if err := review.Apply(&out, &out); err != nil {
		t.Fatal(err)
	}
	if out.String() != "saved the repo you/agents@main in ~/.config/loadout/config.json\n" {
		t.Errorf("output = %q", out.String())
	}
	saved, err := config.Load(s.configPath)
	if err != nil || saved.Repo != "you/agents@main" || saved.Store != "" {
		t.Errorf("saved config = %+v, %v", saved, err)
	}
	if s.settingsFlow().Where != "you/agents@main" {
		t.Error("Where did not follow the saved repo")
	}
}

func TestSettingsNoteForCheckout(t *testing.T) {
	s := settingsState(t, sourceFlags{hasSource: true, source: "/src/agents", fromCheckout: true})
	if note := s.settingsFlow().Note; note != "This run reads items from the checkout at /src/agents; the saved repo applies to later runs." {
		t.Errorf("note = %q", note)
	}
}

func TestSettingsCopyOffersDetectedHarnesses(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("TestWindowsSettingsSaveSymlinks covers the Windows defaults")
	}
	s := settingsState(t, sourceFlags{})
	ids := func(flow ui.SettingsFlow) string {
		var ids []string
		for _, c := range flow.Harnesses {
			ids = append(ids, c.ID)
		}
		return strings.Join(ids, ",")
	}
	if got := ids(s.settingsFlow()); got != "" {
		t.Errorf("nothing detected: offered %q", got)
	}
	if err := os.Mkdir(filepath.Join(s.ctx.Home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	flow := s.settingsFlow()
	if got := ids(flow); got != "claude" {
		t.Errorf("offered %q, want claude", got)
	}
	s.showAll = true
	if got, want := ids(s.settingsFlow()), strings.Join(harness.IDs(s.ctx.Harnesses), ","); got != want {
		t.Errorf("--all offered %q, want %q", got, want)
	}

	// Harnesses that were not offered keep their mode: codex its override,
	// and antigravity its default.
	s.showAll = false
	s.cfg.Copy = map[string]bool{"codex": true}
	ctx, err := s.ctx.WithCopy(s.cfg.Copy)
	if err != nil {
		t.Fatal(err)
	}
	s.ctx = ctx
	flow = s.settingsFlow()
	if _, ok, err := flow.Review(ui.SettingCopy, "none"); ok || err != nil {
		t.Fatalf("unchanged: ok = %v, err = %v", ok, err)
	}
	review, ok, err := flow.Review(ui.SettingCopy, "claude")
	if !ok || err != nil {
		t.Fatalf("review: ok = %v, err = %v", ok, err)
	}
	if !strings.Contains(review.Text, "  Copy: none → claude\n") {
		t.Errorf("review:\n%s", review.Text)
	}
	var stdout, stderr bytes.Buffer
	if err := review.Apply(&stdout, &stderr); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(s.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"claude": true, "codex": true}; !maps.Equal(saved.Copy, want) {
		t.Errorf("saved copy = %v, want %v", saved.Copy, want)
	}
}
