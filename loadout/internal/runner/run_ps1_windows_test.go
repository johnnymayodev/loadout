// Package runner_test on Windows drives run.ps1. The test binary stands in for
// the loadout executable, so nothing is downloaded.
package runner_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const asset = "loadout-windows-x64.exe"

func TestMain(m *testing.M) {
	if os.Getenv("LOADOUT_STUB") != "" {
		fmt.Printf("stub ran %q\n", os.Args[1:])
		os.Exit(7)
	}
	os.Exit(m.Run())
}

// installStub writes the stand-in executable to dir and its checksum to sums,
// and returns the executable's path.
func installStub(t *testing.T, dir, sums string) string {
	t.Helper()
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(dir, asset)
	if err := os.WriteFile(exe, data, 0o755); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	if err := os.WriteFile(filepath.Join(dir, sums), []byte(hex.EncodeToString(sum[:])+"  "+asset+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return exe
}

// powerShell7Modules returns a module directory whose Utility module hides the
// built-in one from Windows PowerShell 5.1, as PowerShell 7's does when it
// starts 5.1 and passes on its PSModulePath.
func powerShell7Modules(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "Microsoft.PowerShell.Utility")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `@{
  ModuleVersion = '7.0.0.0'
  CompatiblePSEditions = @('Core')
  PowerShellVersion = '3.0'
  CmdletsToExport = @('Get-FileHash')
  NestedModules = @('Microsoft.PowerShell.Commands.Utility.dll')
}`
	if err := os.WriteFile(filepath.Join(dir, "Microsoft.PowerShell.Utility.psd1"), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

// runScript copies run.ps1 into dir and runs it there, as if from PowerShell 7.
func runScript(t *testing.T, dir, localAppData string, args ...string) (int, string) {
	t.Helper()
	script, err := os.ReadFile(filepath.Join("..", "..", "run.ps1"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "run.ps1")
	if err := os.WriteFile(path, script, 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("powershell.exe", append([]string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", path}, args...)...)
	cmd.Env = append(os.Environ(), "LOADOUT_STUB=1", "LOCALAPPDATA="+localAppData, "PSModulePath="+powerShell7Modules(t))
	output, err := cmd.CombinedOutput()
	if cmd.ProcessState == nil {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), string(output)
}

func TestPowerShellRunnerRunsTheCommittedBinary(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	exe := installStub(t, filepath.Join(dir, "bin"), "checksums.txt")

	code, output := runScript(t, dir, cache, "skills", "--list", "a b")
	if code != 7 || !strings.Contains(output, `stub ran ["skills" "--list" "a b"]`) {
		t.Errorf("exit %d, output:\n%s", code, output)
	}

	file, err := os.OpenFile(exe, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteString("tampered"); err != nil {
		t.Fatal(err)
	}
	file.Close()
	code, output = runScript(t, dir, cache)
	if code != 1 || strings.Contains(output, "stub ran") || !strings.Contains(output, "checksum verification failed") {
		t.Errorf("modified binary: exit %d, output:\n%s", code, output)
	}
	if entries, _ := os.ReadDir(cache); len(entries) != 0 {
		t.Errorf("the checkout run wrote to the cache: %v", entries)
	}
}

func TestPowerShellRunnerRunsTheCachedBinary(t *testing.T) {
	script, err := os.ReadFile(filepath.Join("..", "..", "run.sh"))
	if err != nil {
		t.Fatal(err)
	}
	version := regexp.MustCompile(`(?m)^version=(\S+)$`).FindSubmatch(script)
	if version == nil {
		t.Fatal("run.sh has no version= line")
	}
	cache := t.TempDir()
	installStub(t, filepath.Join(cache, "loadout", "cache", "v"+string(version[1]), "windows-x64"), "checksums-windows-x64.txt")

	code, output := runScript(t, t.TempDir(), cache, "--version")
	if code != 7 || !strings.Contains(output, `stub ran ["--version"]`) {
		t.Errorf("exit %d, output:\n%s", code, output)
	}
}
