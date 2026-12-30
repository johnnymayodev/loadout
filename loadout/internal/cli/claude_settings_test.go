package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/cli"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// settingsHome is a home with the settings installed in the store and, when
// doc is not empty, a Claude Code settings file.
func settingsHome(t *testing.T, doc string) (home, target string) {
	t.Helper()
	home = t.TempDir()
	mustMkdirAll(t, filepath.Join(home, harness.SourceDirName, "settings"))
	mustWriteFile(t, filepath.Join(home, harness.SourceDirName, "settings", "claude.json"), `{"attribution": {"commit": "", "pr": ""}}`)
	install(t, home, store.SettingsID)
	target = filepath.Join(home, ".claude", "settings.json")
	mustMkdirAll(t, filepath.Dir(target))
	if doc != "" {
		mustWriteFile(t, target, doc)
	}
	return home, target
}

func runCLI(t *testing.T, home, stdin string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.RunWith(args, cli.Options{
		LookupEnv:   lookupEnv(scenarioEnv(home)),
		Cwd:         home,
		Stdin:       strings.NewReader(stdin),
		Stdout:      &stdout,
		Stderr:      &stderr,
		CodeloadURL: notFoundServer(t),
	})
	return code, stdout.String(), stderr.String()
}

func assertFile(t *testing.T, path, want string) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil || string(got) != want {
		t.Errorf("%s = %q, %v; want %q", path, got, err, want)
	}
}

func TestSettingsLinkCommand(t *testing.T) {
	home, target := settingsHome(t, `{"a": 1}`)
	const merged = `{"a": 1, "attribution": {"commit": "", "pr": ""}}`

	if code, out, errOut := runCLI(t, home, "", "settings", "--list"); code != 0 || !strings.Contains(out, "not linked") || !strings.Contains(out, `attribution.pr = ""`) {
		t.Errorf("--list: exit %d\n%s%s", code, out, errOut)
	}
	if code, _, _ := runCLI(t, home, "no\n", "settings", "link"); code != 0 {
		t.Errorf("declined: exit %d", code)
	}
	assertFile(t, target, `{"a": 1}`)

	if code, out, errOut := runCLI(t, home, "yes\n", "settings", "link"); code != 0 || !strings.Contains(out, "merged settings into ~/.claude/settings.json") {
		t.Fatalf("link: exit %d\n%s%s", code, out, errOut)
	}
	assertFile(t, target, merged)
	if code, out, _ := runCLI(t, home, "", "settings", "link"); code != 0 || !strings.Contains(out, "No changes made.") {
		t.Errorf("second link: exit %d\n%s", code, out)
	}
	assertFile(t, target, merged)

	code, _, errOut := runCLI(t, home, "yes\n", "settings", "unlink")
	if code != 1 || !strings.Contains(errOut, "removal requires interactive confirmation") {
		t.Errorf("unlink without a terminal: exit %d, %s", code, errOut)
	}
	assertFile(t, target, merged)
}

func TestSettingsLinkConflicts(t *testing.T) {
	const doc = `{"attribution": {"commit": "mine"}}`
	home, target := settingsHome(t, doc)
	code, out, errOut := runCLI(t, home, "yes\n", "settings", "link")
	if code != 1 || !strings.Contains(out, `attribution.commit is "mine", not ""`) || !strings.Contains(errOut, "--replace") {
		t.Errorf("conflict: exit %d\n%s%s", code, out, errOut)
	}
	assertFile(t, target, `{"attribution": {"commit": "mine", "pr": ""}}`)

	code, out, errOut = runCLI(t, home, "yes\n", "settings", "link", "--replace")
	if code != 0 || !strings.Contains(out, `attribution.commit: "mine" → ""`) {
		t.Errorf("replace: exit %d\n%s%s", code, out, errOut)
	}
	assertFile(t, target, `{"attribution": {"commit": "", "pr": ""}}`)
}

func TestSettingsCommandErrors(t *testing.T) {
	const doc = `{"attribution": "off"}`
	home, target := settingsHome(t, doc)
	code, _, errOut := runCLI(t, home, "yes\n", "settings", "link")
	if code != 1 || !strings.Contains(errOut, "attribution is not a JSON object") {
		t.Errorf("exit %d, %s", code, errOut)
	}
	assertFile(t, target, doc)

	if code, _, errOut := runCLI(t, t.TempDir(), "", "settings", "link"); code != 1 || !strings.Contains(errOut, "is not in the store") {
		t.Errorf("not installed: exit %d, %s", code, errOut)
	}
	if code, out, _ := runCLI(t, home, "", "settings", "unlink"); code != 0 || !strings.Contains(out, "is not linked") {
		t.Errorf("unlink when not linked: exit %d, %s", code, out)
	}
	for _, args := range [][]string{{"settings"}, {"settings", "link", "--force"}, {"settings", "unlink", "--replace"}} {
		if code, _, _ := runCLI(t, home, "", args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestSyncMergesLinkedSettings(t *testing.T) {
	home, target := settingsHome(t, `{}`)
	if code, _, errOut := runCLI(t, home, "yes\n", "settings", "link"); code != 0 {
		t.Fatalf("link: exit %d, %s", code, errOut)
	}
	mustWriteFile(t, target, `{"a": 1}`)
	if code, out, errOut := runCLI(t, home, "", "sync"); code != 0 {
		t.Fatalf("sync: exit %d\n%s%s", code, out, errOut)
	}
	assertFile(t, target, `{"a": 1, "attribution": {"commit": "", "pr": ""}}`)

	mustWriteFile(t, target, `{broken`)
	if code, _, errOut := runCLI(t, home, "", "sync"); code != 1 || !strings.Contains(errOut, "not valid JSON") {
		t.Errorf("sync with a broken file: exit %d, %s", code, errOut)
	}
	assertFile(t, target, `{broken`)
}
