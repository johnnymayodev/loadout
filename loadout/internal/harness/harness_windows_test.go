package harness

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWindowsHomeFallsBackToUserProfile(t *testing.T) {
	const profile = `C:\Users\me`
	cases := map[string]struct {
		env  map[string]string
		want string
	}{
		"HOME unset":       {map[string]string{"USERPROFILE": profile}, profile},
		"HOME is not ours": {map[string]string{"HOME": "/c/Users/me", "USERPROFILE": profile}, profile},
		"HOME wins":        {map[string]string{"HOME": `D:\home`, "USERPROFILE": profile}, `D:\home`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			if got, err := ResolveHome(lookupFrom(tc.env)); err != nil || got != tc.want {
				t.Errorf("ResolveHome = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestWindowsCopiesByDefault(t *testing.T) {
	ctx, err := BuildContext(lookupFrom(map[string]string{"USERPROFILE": `C:\Users\me`}), `C:\work`, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range ctx.Harnesses {
		if !h.Copy {
			t.Errorf("%s does not copy by default", h.ID)
		}
	}
	next, err := ctx.WithCopy(map[string]bool{"claude": false})
	if err != nil {
		t.Fatal(err)
	}
	if harnessByID(t, next, "claude").Copy {
		t.Error("the config cannot turn symlinks on")
	}
}

func TestWindowsHasExecutable(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.exe", "b.cmd", "c.ps1", "d"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]bool{"a": true, "b": true, "c": false, "d": false} {
		if got := HasExecutable(name, `C:\nonexistent;`+dir, `C:\`); got != want {
			t.Errorf("HasExecutable(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestWindowsPaths(t *testing.T) {
	if !SamePath(`c:\users\Me\.loadout`, `C:\Users\me\.loadout\`) {
		t.Error("SamePath is case-sensitive")
	}
	if got := DisplayPath(`C:\Users\me\.claude\CLAUDE.md`, `C:\Users\me`); got != "~/.claude/CLAUDE.md" {
		t.Errorf("DisplayPath = %q", got)
	}
	if got := DisplayPath(`D:\store`, `C:\Users\me`); got != `D:\store` {
		t.Errorf("DisplayPath on another drive = %q", got)
	}
}
