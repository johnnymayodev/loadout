package plan

import (
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
)

// TestWindowsMoveAcrossDrives moves a store whose harnesses hold copies, with
// the error Windows reports for a rename to another drive.
func TestWindowsMoveAcrossDrives(t *testing.T) {
	f, _ := copyFixture(t)
	from, to := f.ctx.Store, f.ctx.Home+`\stores\agents`
	rename = func(a, b string) error {
		if a == from {
			return &os.LinkError{Op: "rename", Old: a, New: b, Err: syscall.Errno(17)}
		}
		return os.Rename(a, b)
	}
	t.Cleanup(func() { rename = os.Rename })

	p, err := Move(f.ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	stdout, _, err := applyMove(t, f, p, func() error { return nil })
	if err != nil || !strings.Contains(stdout, "copied ~/.loadout to ~/stores/agents\n") {
		t.Fatalf("ApplyMove = %v, stdout:\n%s", err, stdout)
	}
	if _, err := os.Lstat(from); !harness.MissingPath(err) {
		t.Errorf("the old store is still there: %v", err)
	}
}

func TestWindowsMoveRejectsStoreInAnotherCase(t *testing.T) {
	f, _ := copyFixture(t)
	if _, err := Move(f.ctx, strings.ToUpper(f.ctx.Store)+`\inner`); err == nil || !strings.Contains(err.Error(), "inside the current store") {
		t.Errorf("Move error = %v", err)
	}
}
