package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

// TestWindowsLinkCopies links with only USERPROFILE set and no symlink
// rights assumed: every harness gets a copy, and an edited copy is re-synced.
func TestWindowsLinkCopies(t *testing.T) {
	home := t.TempDir()
	env := map[string]string{"USERPROFILE": home, "PATH": ""}
	source := filepath.Join(home, ".loadout", "AGENTS.global.md")
	if err := os.MkdirAll(filepath.Dir(source), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(source, []byte("# rules\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hash, err := store.Hash(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveManifest(filepath.Dir(source), store.Manifest{Items: []store.Entry{{ID: store.InstructionsID, Source: "local:x", Hash: hash}}}); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := RunWith(args, Options{
			LookupEnv: func(k string) (string, bool) { v, ok := env[k]; return v, ok },
			Cwd:       home, Stdin: strings.NewReader("yes\n"), Stdout: &stdout, Stderr: &stderr,
		})
		if code != 0 {
			t.Fatalf("%v: exit %d\n%s%s", args, code, stdout.String(), stderr.String())
		}
		return stdout.String()
	}

	if out := run("link"); strings.Contains(out, "symlink ~") || !strings.Contains(out, "created copy ~/.claude/CLAUDE.md\n") {
		t.Errorf("link output:\n%s", out)
	}
	target := filepath.Join(home, ".claude", "CLAUDE.md")
	if err := os.WriteFile(target, []byte("edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("sync")
	if data, err := os.ReadFile(target); err != nil || string(data) != "# rules\n" {
		t.Errorf("copy after sync = %q, %v", data, err)
	}
}

func TestWindowsSettingsSaveSymlinks(t *testing.T) {
	s := settingsState(t, sourceFlags{})
	if err := os.Mkdir(filepath.Join(s.ctx.Home, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	review, ok, err := s.settingsFlow().Review(ui.SettingCopy, "none")
	if !ok || err != nil {
		t.Fatalf("review: ok = %v, err = %v", ok, err)
	}
	var out bytes.Buffer
	if err := review.Apply(&out, &out); err != nil {
		t.Fatal(err)
	}
	saved, err := config.Load(s.configPath)
	if err != nil || len(saved.Copy) != 1 || saved.Copy["claude"] {
		t.Errorf("saved copy = %v, %v; want only claude: false", saved.Copy, err)
	}
}

func TestWindowsExpandStorePath(t *testing.T) {
	if got, err := expandStorePath(`~\store`, `C:\Users\me`); err != nil || got != `C:\Users\me\store` {
		t.Errorf("expandStorePath = %q, %v", got, err)
	}
}
