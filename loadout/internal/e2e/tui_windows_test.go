// Package e2e_test on Windows drives the built binary through a real
// pseudo-console, the counterpart of the pty that the Unix tests use.
package e2e_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// console is a process attached to its own pseudo-console.
type console struct {
	t       *testing.T
	process windows.Handle
	input   windows.Handle

	mu     sync.Mutex
	screen bytes.Buffer
}

func startConsole(t *testing.T, exe string, env []string, dir string, args ...string) *console {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var inRead, inWrite, outRead, outWrite, pseudo windows.Handle
	check(windows.CreatePipe(&inRead, &inWrite, nil, 0))
	check(windows.CreatePipe(&outRead, &outWrite, nil, 0))
	check(windows.CreatePseudoConsole(windows.Coord{X: 120, Y: 40}, inRead, outWrite, 0, &pseudo))
	windows.CloseHandle(inRead)
	windows.CloseHandle(outWrite)

	attributes, err := windows.NewProcThreadAttributeList(1)
	check(err)
	defer attributes.Delete()
	// The attribute's value is the handle itself, not a pointer to it.
	check(attributes.Update(windows.PROC_THREAD_ATTRIBUTE_PSEUDOCONSOLE, *(*unsafe.Pointer)(unsafe.Pointer(&pseudo)), unsafe.Sizeof(pseudo)))

	command, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{exe}, args...)))
	check(err)
	workDir, err := windows.UTF16PtrFromString(dir)
	check(err)
	var block []uint16
	for _, entry := range env {
		encoded, err := windows.UTF16FromString(entry)
		check(err)
		block = append(block, encoded...)
	}
	block = append(block, 0)

	startup := windows.StartupInfoEx{ProcThreadAttributeList: attributes.List()}
	startup.Cb = uint32(unsafe.Sizeof(startup))
	// Without this the child inherits the test's own redirected handles.
	startup.Flags = windows.STARTF_USESTDHANDLES
	var info windows.ProcessInformation
	check(windows.CreateProcess(nil, command, nil, nil, false,
		windows.EXTENDED_STARTUPINFO_PRESENT|windows.CREATE_UNICODE_ENVIRONMENT,
		&block[0], workDir, &startup.StartupInfo, &info))
	windows.CloseHandle(info.Thread)

	c := &console{t: t, process: info.Process, input: inWrite}
	go func() {
		buffer := make([]byte, 64<<10)
		for {
			var n uint32
			if err := windows.ReadFile(outRead, buffer, &n, nil); err != nil || n == 0 {
				return
			}
			c.mu.Lock()
			c.screen.Write(buffer[:n])
			c.mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		windows.TerminateProcess(c.process, 1)
		windows.WaitForSingleObject(c.process, 5000)
		windows.ClosePseudoConsole(pseudo)
		windows.CloseHandle(c.process)
		windows.CloseHandle(c.input)
		windows.CloseHandle(outRead)
	})
	return c
}

func (c *console) text() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.screen.String()
}

// press waits for marker to appear in the output since the last press, then
// sends keys.
func (c *console) press(marker, keys string) {
	c.t.Helper()
	for deadline := time.Now().Add(20 * time.Second); !strings.Contains(c.text(), marker); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			c.t.Fatalf("%q never appeared:\n%q", marker, c.text())
		}
	}
	c.mu.Lock()
	c.screen.Reset()
	c.mu.Unlock()
	var n uint32
	if err := windows.WriteFile(c.input, []byte(keys), &n, nil); err != nil {
		c.t.Fatal(err)
	}
}

func (c *console) exitCode() uint32 {
	c.t.Helper()
	if event, err := windows.WaitForSingleObject(c.process, 10000); err != nil || event != windows.WAIT_OBJECT_0 {
		c.t.Fatalf("the program did not exit (%d, %v):\n%q", event, err, c.text())
	}
	var code uint32
	if err := windows.GetExitCodeProcess(c.process, &code); err != nil {
		c.t.Fatal(err)
	}
	return code
}

func write(t *testing.T, path, contents string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestWindowsDownloadAndLink installs the instructions from a checkout in the
// Catalog tab and links them into Claude Code in the Harnesses tab, with HOME
// unset as in PowerShell.
func TestWindowsDownloadAndLink(t *testing.T) {
	exe := filepath.Join(t.TempDir(), "loadout.exe")
	build := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w", "-o", exe, "github.com/johnnymayodev/loadout/loadout/cmd/loadout")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, output)
	}

	home := t.TempDir()
	checkout := filepath.Join(home, "agents")
	write(t, filepath.Join(checkout, "AGENTS.global.md"), "# rules\n")
	write(t, filepath.Join(home, ".claude", "settings.json"), "{}\n")
	env := []string{"USERPROFILE=" + home, "PATH=", "SystemRoot=" + os.Getenv("SystemRoot"), "TERM=xterm-256color"}

	c := startConsole(t, exe, env, home, "--source", checkout)
	c.press("No pending changes", " ")
	c.press("1 to download", "\r")
	c.press("Store plan", "\r")
	c.press("installed", "\r")
	c.press("No pending changes", "2")
	c.press("create 0", " ")
	c.press("create 1", "\r")
	c.press("copy of", "\r")
	c.press("created copy", "\r")
	c.press("create 0", "q")
	if code := c.exitCode(); code != 0 {
		t.Errorf("exit code = %d:\n%s", code, c.text())
	}

	data, err := os.ReadFile(filepath.Join(home, ".claude", "CLAUDE.md"))
	if err != nil || string(data) != "# rules\n" {
		t.Errorf("CLAUDE.md = %q, %v", data, err)
	}
	m, err := store.LoadManifest(filepath.Join(home, ".loadout"))
	if err != nil || len(m.Items) != 1 || len(m.Copies) != 1 {
		t.Errorf("manifest = %+v, %v", m, err)
	}
}
