package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/cli"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

// writeDependentSkills installs user, which requires base, and lone, which
// requires a skill that is not installed.
func writeDependentSkills(t *testing.T, home string) {
	t.Helper()
	root := filepath.Join(home, harness.SourceDirName, "skills", "dev")
	for name, requires := range map[string]string{"base": "", "user": "base", "lone": "missing"} {
		mustMkdirAll(t, filepath.Join(root, name))
		front := "---\nname: " + name + "\n"
		if requires != "" {
			front += "metadata:\n  requires: " + requires + "\n"
		}
		mustWriteFile(t, filepath.Join(root, name, "SKILL.md"), front+"---\n")
	}
	install(t, home, "skills/dev/base", "skills/dev/lone", "skills/dev/user")
}

func runSkills(t *testing.T, home string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.RunWith(append([]string{"skills"}, args...), cli.Options{
		LookupEnv:   lookupEnv(scenarioEnv(home)),
		Cwd:         home,
		Stdin:       strings.NewReader("yes\n"),
		Stdout:      &stdout,
		Stderr:      &stderr,
		CodeloadURL: notFoundServer(t),
	})
	return code, stdout.String(), stderr.String()
}

func TestSkillsLinkLinksRequiredSkills(t *testing.T) {
	testenv.NeedsSymlinks(t)
	home := t.TempDir()
	writeDependentSkills(t, home)
	if code, out, errOut := runSkills(t, home, "link", "user"); code != 0 {
		t.Fatalf("exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	for _, name := range []string{"user", "base"} {
		if _, err := os.Lstat(filepath.Join(home, ".agents", "skills", name)); err != nil {
			t.Errorf("%s not linked: %v", name, err)
		}
	}

	code, _, errOut := runSkills(t, home, "link", "lone")
	if code != 1 || !strings.Contains(errOut, "lone requires missing, which is not installed") {
		t.Errorf("linking with a missing requirement: exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Lstat(filepath.Join(home, ".agents", "skills", "lone")); err == nil {
		t.Error("lone was linked despite the missing requirement")
	}
}

func TestSkillsUnlinkRefusesRequiredSkill(t *testing.T) {
	testenv.NeedsSymlinks(t)
	home := t.TempDir()
	writeDependentSkills(t, home)
	if code, out, errOut := runSkills(t, home, "link", "user"); code != 0 {
		t.Fatalf("link: exit %d\nstdout:\n%s\nstderr:\n%s", code, out, errOut)
	}
	code, _, errOut := runSkills(t, home, "unlink", "base")
	if code != 1 || !strings.Contains(errOut, "base is required by user (in ") {
		t.Errorf("unlinking a required skill: exit %d, stderr %q", code, errOut)
	}
	if _, err := os.Lstat(filepath.Join(home, ".agents", "skills", "base")); err != nil {
		t.Errorf("base was unlinked: %v", err)
	}

	// Nothing requires user, so its unlink gets as far as the confirmation,
	// which needs a terminal.
	_, _, errOut = runSkills(t, home, "unlink", "user")
	if strings.Contains(errOut, "is required by") || !strings.Contains(errOut, "removal requires interactive confirmation") {
		t.Errorf("unlinking user: stderr %q", errOut)
	}
}
