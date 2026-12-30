package plan

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

const (
	managedSettings = "{\n  \"attribution\": {\n    \"commit\": \"\",\n    \"pr\": \"\"\n  }\n}\n"
	userSettings    = "{\n  \"model\": \"opus\",\n  \"n\": 12345678901234567890\n}\n"
	mergedSettings  = "{\n  \"model\": \"opus\",\n  \"n\": 12345678901234567890,\n  \"attribution\": {\n    \"commit\": \"\",\n    \"pr\": \"\"\n  }\n}\n"
)

// newSettingsFixture is a store fixture with the settings item installed.
func newSettingsFixture(t *testing.T) (storeFixture, harness.Harness) {
	t.Helper()
	f := newStoreFixture(t)
	putFile(t, filepath.Join(f.srcRoot, "settings", "claude.json"), managedSettings)
	f.install(t, store.SettingsID)
	return f, harnessByID(t, f.ctx, "claude")
}

func (f storeFixture) link(t *testing.T, h harness.Harness) SettingsPlan {
	t.Helper()
	p, err := SettingsLink(f.ctx, h, false)
	if err != nil {
		t.Fatal(err)
	}
	f.applySettings(t, p)
	return p
}

func (f storeFixture) applySettings(t *testing.T, p SettingsPlan) {
	t.Helper()
	if err := ApplySettings(p, f.ctx, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

// assertNoLeftovers fails when a staged file was left beside the settings.
func assertNoLeftovers(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".loadout-") {
			t.Errorf("staged file left behind: %s", e.Name())
		}
	}
}

func TestSettingsLinkAndUnlink(t *testing.T) {
	f, claude := newSettingsFixture(t)
	putFile(t, claude.Settings, userSettings)
	if err := os.Chmod(claude.Settings, 0o600); err != nil {
		t.Fatal(err)
	}

	p, err := SettingsLink(f.ctx, claude, false)
	if err != nil {
		t.Fatal(err)
	}
	text := RenderSettingsPlan(p, f.ctx)
	for _, want := range []string{"Settings plan: ~/.claude/settings.json", "Add:", `attribution.commit = ""`, `attribution.pr = ""`} {
		if !strings.Contains(text, want) {
			t.Errorf("review lacks %q:\n%s", want, text)
		}
	}
	if got := readFile(t, claude.Settings); got != userSettings {
		t.Fatalf("planning changed the file:\n%s", got)
	}
	f.applySettings(t, p)
	if got := readFile(t, claude.Settings); got != mergedSettings {
		t.Fatalf("got:\n%s\nwant:\n%s", got, mergedSettings)
	}
	if info, _ := os.Stat(claude.Settings); runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Errorf("mode = %v, want 0600", info.Mode().Perm())
	}
	assertNoLeftovers(t, filepath.Dir(claude.Settings))

	// Linking again must not rewrite the file.
	before, _ := os.Stat(claude.Settings)
	again, err := SettingsLink(f.ctx, claude, false)
	if err != nil || !again.Empty() {
		t.Fatalf("second link: empty = %v, err = %v", again.Empty(), err)
	}
	f.applySettings(t, again)
	if after, _ := os.Stat(claude.Settings); !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Error("the second link rewrote the file")
	}

	un, err := SettingsUnlink(f.ctx, claude)
	if err != nil {
		t.Fatal(err)
	}
	f.applySettings(t, un)
	if got := readFile(t, claude.Settings); got != userSettings {
		t.Errorf("after unlink:\n%s\nwant:\n%s", got, userSettings)
	}
	if m := f.manifest(t); len(m.Merges) != 0 {
		t.Errorf("merges still recorded: %+v", m.Merges)
	}
}

func TestSettingsLinkCreatesMissingFile(t *testing.T) {
	f, claude := newSettingsFixture(t)
	f.link(t, claude)
	if got := readFile(t, claude.Settings); got != managedSettings {
		t.Errorf("got:\n%s\nwant:\n%s", got, managedSettings)
	}
}

func TestSettingsAlreadyThereAreNotOwned(t *testing.T) {
	f, claude := newSettingsFixture(t)
	putFile(t, claude.Settings, mergedSettings)
	before, _ := os.Stat(claude.Settings)
	if p := f.link(t, claude); p.Result.Changed {
		t.Error("the plan changes a file that has every setting")
	}
	if after, _ := os.Stat(claude.Settings); !os.SameFile(before, after) {
		t.Error("the file was rewritten")
	}
	un, err := SettingsUnlink(f.ctx, claude)
	if err != nil {
		t.Fatal(err)
	}
	f.applySettings(t, un)
	if got := readFile(t, claude.Settings); got != mergedSettings {
		t.Errorf("unlink removed settings loadout did not add:\n%s", got)
	}
}

func TestSettingsUnusableFilesStayUntouched(t *testing.T) {
	for doc, message := range map[string]string{
		"":                      "not valid JSON",
		"{\"a\": 1,}\n":         "not valid JSON",
		"[]\n":                  "top level is not a JSON object",
		`{"attribution": true}`: "attribution is not a JSON object",
	} {
		f, claude := newSettingsFixture(t)
		putFile(t, claude.Settings, doc)
		_, err := SettingsLink(f.ctx, claude, true)
		if err == nil || !strings.Contains(err.Error(), message) || !strings.Contains(err.Error(), claude.Settings) {
			t.Errorf("%q: error = %v, want %q and the path", doc, err, message)
		}
		if got := readFile(t, claude.Settings); got != doc {
			t.Errorf("%q became %q", doc, got)
		}
	}

	f, claude := newSettingsFixture(t)
	if err := os.MkdirAll(claude.Settings, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := SettingsLink(f.ctx, claude, false); err == nil || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("directory: error = %v", err)
	}
}

func TestSettingsWriteThroughSymlink(t *testing.T) {
	f, claude := newSettingsFixture(t)
	real := filepath.Join(f.ctx.Home, "dotfiles", "claude.json")
	putFile(t, real, userSettings)
	if err := os.MkdirAll(filepath.Dir(claude.Settings), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.Symlink(t, filepath.Join("..", "dotfiles", "claude.json"), claude.Settings)
	f.link(t, claude)
	if info, err := os.Lstat(claude.Settings); err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Errorf("the symlink was replaced (%v)", err)
	}
	if got := readFile(t, real); got != mergedSettings {
		t.Errorf("symlink target:\n%s", got)
	}

	if err := os.Remove(real); err != nil {
		t.Fatal(err)
	}
	if _, err := SettingsLink(f.ctx, claude, false); err == nil || !strings.Contains(err.Error(), "broken symlink") {
		t.Errorf("broken symlink: error = %v", err)
	}
}

func TestSettingsChangedAfterPlanning(t *testing.T) {
	f, claude := newSettingsFixture(t)
	for _, start := range []string{"", userSettings} {
		if start != "" {
			putFile(t, claude.Settings, start)
		}
		p, err := SettingsLink(f.ctx, claude, false)
		if err != nil {
			t.Fatal(err)
		}
		putFile(t, claude.Settings, `{"new": true}`)
		if err := ApplySettings(p, f.ctx, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "changed after planning") {
			t.Errorf("error = %v", err)
		}
		if got := readFile(t, claude.Settings); got != `{"new": true}` {
			t.Errorf("the newer content was lost: %s", got)
		}
		if m := f.manifest(t); len(m.Merges) != 0 {
			t.Errorf("a failed merge was recorded: %+v", m.Merges)
		}
		assertNoLeftovers(t, filepath.Dir(claude.Settings))
	}
}

func TestSettingsRenameFailureLeavesFile(t *testing.T) {
	f, claude := newSettingsFixture(t)
	putFile(t, claude.Settings, userSettings)
	p, err := SettingsLink(f.ctx, claude, false)
	if err != nil {
		t.Fatal(err)
	}
	rename = func(string, string) error { return errors.New("disk on fire") }
	defer func() { rename = os.Rename }()
	if err := ApplySettings(p, f.ctx, &bytes.Buffer{}); err == nil {
		t.Fatal("ApplySettings unexpectedly succeeded")
	}
	if got := readFile(t, claude.Settings); got != userSettings {
		t.Errorf("the file changed:\n%s", got)
	}
	assertNoLeftovers(t, filepath.Dir(claude.Settings))
}

func TestSettingsUndoneWhenManifestCannotBeSaved(t *testing.T) {
	for _, start := range []string{"", userSettings} {
		f, claude := newSettingsFixture(t)
		if start != "" {
			putFile(t, claude.Settings, start)
		}
		p, err := SettingsLink(f.ctx, claude, false)
		if err != nil {
			t.Fatal(err)
		}
		ledger, err := LoadLedger(f.ctx.Store)
		if err != nil {
			t.Fatal(err)
		}
		// A store path below a regular file cannot hold a manifest.
		blocked := filepath.Join(t.TempDir(), "file")
		putFile(t, blocked, "")
		ledger.dir = filepath.Join(blocked, "store")
		if _, err := applySettings(p, ledger, f.ctx, &bytes.Buffer{}); err == nil {
			t.Fatal("applySettings unexpectedly succeeded")
		}
		if start == "" {
			if _, err := os.Lstat(claude.Settings); !harness.MissingPath(err) {
				t.Errorf("the created file was left behind (%v)", err)
			}
		} else if got := readFile(t, claude.Settings); got != start {
			t.Errorf("the file was not put back:\n%s", got)
		}
	}
}

func TestStoreUpdateAndDeleteCarrySettings(t *testing.T) {
	f, claude := newSettingsFixture(t)
	putFile(t, claude.Settings, userSettings)
	f.link(t, claude)

	putFile(t, filepath.Join(f.srcRoot, "settings", "claude.json"), `{"attribution": {"commit": "", "pr": "x"}, "added": true}`)
	p := f.plan(t, StoreRequest{Update: []string{store.SettingsID}})
	if text := RenderStorePlan(p, f.ctx); !strings.Contains(text, `attribution.pr: "" → "x"`) || !strings.Contains(text, "added = true") {
		t.Errorf("the update review does not list the settings:\n%s", text)
	}
	f.apply(t, p)
	want := strings.Replace(strings.TrimSuffix(mergedSettings, "\n}\n"), `"pr": ""`, `"pr": "x"`, 1) + ",\n  \"added\": true\n}\n"
	if got := readFile(t, claude.Settings); got != want {
		t.Errorf("after the update:\n%s\nwant:\n%s", got, want)
	}

	// An unrelated store change keeps the record.
	f.install(t, "skills/global/why")
	f.apply(t, f.plan(t, StoreRequest{Delete: []string{"skills/global/why"}}))
	if m := f.manifest(t); len(m.Merges) != 1 {
		t.Fatalf("merges = %+v, want one", m.Merges)
	}

	p = f.plan(t, StoreRequest{Delete: []string{store.SettingsID}})
	rename = func(from, to string) error {
		if from == f.path(store.SettingsID) {
			return errors.New("disk on fire")
		}
		return os.Rename(from, to)
	}
	err := ApplyStore(p, f.ctx, &bytes.Buffer{}, &bytes.Buffer{})
	rename = os.Rename
	if err == nil {
		t.Fatal("ApplyStore unexpectedly succeeded")
	}
	if got := readFile(t, claude.Settings); got != want || len(f.manifest(t).Merges) != 1 {
		t.Errorf("a failed delete was not rolled back:\n%s", got)
	}

	f.apply(t, f.plan(t, StoreRequest{Delete: []string{store.SettingsID}}))
	if got := readFile(t, claude.Settings); got != userSettings {
		t.Errorf("after the delete:\n%s", got)
	}
	if m := f.manifest(t); len(m.Merges) != 0 || len(m.Items) != 0 {
		t.Errorf("manifest = %+v, want empty", m)
	}
}

func TestSettingsSync(t *testing.T) {
	f, claude := newSettingsFixture(t)
	putFile(t, claude.Settings, userSettings)
	sync := func() []SettingsPlan {
		t.Helper()
		plans, err := SettingsSync(f.ctx)
		if err != nil {
			t.Fatal(err)
		}
		return plans
	}
	if plans := sync(); len(plans) != 0 {
		t.Fatal("sync touches settings that are not linked")
	}
	f.link(t, claude)
	if plans := sync(); len(plans) != 0 {
		t.Fatal("sync has work right after linking")
	}
	putFile(t, claude.Settings, `{"attribution": {"commit": "mine", "pr": ""}}`)
	if plans := sync(); len(plans) != 0 {
		t.Error("sync wants to change a value the user changed")
	}
	putFile(t, claude.Settings, userSettings)
	plans := sync()
	if len(plans) != 1 {
		t.Fatalf("plans = %d, want 1", len(plans))
	}
	f.applySettings(t, plans[0])
	if got := readFile(t, claude.Settings); got != mergedSettings {
		t.Errorf("after the sync:\n%s", got)
	}
}
