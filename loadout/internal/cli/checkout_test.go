package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/cli"
)

// committedCheckout creates an agents checkout with the instructions file,
// skills/global/why, and a committed binary path, which it returns.
func committedCheckout(t *testing.T, root string) string {
	t.Helper()
	mustMkdirAll(t, filepath.Join(root, "skills", "global", "why"))
	mustWriteFile(t, filepath.Join(root, "skills", "global", "why", "SKILL.md"), "# why\n")
	mustWriteFile(t, filepath.Join(root, "AGENTS.global.md"), "# rules\n")
	mustMkdirAll(t, filepath.Join(root, "loadout", "bin"))
	return filepath.Join(root, "loadout", "bin", "loadout-linux-x64")
}

func runFrom(t *testing.T, home, exe string, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.RunWith(args, cli.Options{
		LookupEnv:   lookupEnv(scenarioEnv(home)),
		Cwd:         home,
		Stdin:       strings.NewReader(""),
		Stdout:      &stdout,
		Stderr:      &stderr,
		Executable:  exe,
		CodeloadURL: notFoundServer(t),
	})
	return code, stdout.String(), stderr.String()
}

func TestCommittedBinaryReadsItsCheckout(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "agents")
	exe := committedCheckout(t, root)

	code, stdout, stderr := runFrom(t, home, exe, "catalog", "--list")
	if code != 0 {
		t.Fatalf("exit code = %d; stderr:\n%s", code, stderr)
	}
	if !strings.Contains(stdout, "Catalog: local:"+root) || !strings.Contains(stdout, "why") {
		t.Errorf("stdout does not list the checkout:\n%s", stdout)
	}

	// Commands that take no source still run.
	if code, _, stderr := runFrom(t, home, exe, "--list"); code != 0 {
		t.Errorf("--list exit code = %d; stderr:\n%s", code, stderr)
	}
}

func TestSourceFlagsWinOverTheCheckout(t *testing.T) {
	home := t.TempDir()
	exe := committedCheckout(t, filepath.Join(home, "agents"))
	other := filepath.Join(home, "other")
	mustMkdirAll(t, filepath.Join(other, "skills"))

	code, stdout, stderr := runFrom(t, home, exe, "catalog", "--list", "--source", other)
	if code != 0 || !strings.Contains(stdout, "No items in local:"+other) {
		t.Errorf("--source: exit %d, stdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	code, _, stderr = runFrom(t, home, exe, "catalog", "--list", "--repo", "a/b")
	if code != 1 || !strings.Contains(stderr, "offline:") {
		t.Errorf("--repo: exit %d, stderr:\n%s", code, stderr)
	}
}

func TestOnlyACommittedBinaryFindsACheckout(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "agents")
	committedCheckout(t, root)
	if err := os.Remove(filepath.Join(root, "AGENTS.global.md")); err != nil {
		t.Fatal(err)
	}

	for _, exe := range []string{
		filepath.Join(root, "loadout", "bin", "loadout-linux-x64"), // no instructions file
		filepath.Join(root, "bin", "loadout"),                      // not loadout/bin
		filepath.Join(home, "go-build", "exe", "loadout"),
	} {
		code, _, stderr := runFrom(t, home, exe, "catalog", "--list")
		if code != 1 || !strings.Contains(stderr, "offline:") {
			t.Errorf("%s: exit %d, want the configured repo (offline); stderr:\n%s", exe, code, stderr)
		}
	}
}
