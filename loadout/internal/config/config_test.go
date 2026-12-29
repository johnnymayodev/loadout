package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
)

func TestPath(t *testing.T) {
	if got, want := Path(testenv.Path("/home/user/.config")), testenv.Path("/home/user/.config/loadout/config.json"); got != want {
		t.Fatalf("Path = %q, want %q", got, want)
	}
}

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	cfg, err := Load(filepath.Join(t.TempDir(), "config.json"))
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(cfg, Config{Repo: DefaultRepo}) {
		t.Fatalf("Load = %+v, want defaults", cfg)
	}
}

func TestSaveThenLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "config.json")
	want := Config{Store: testenv.Path("/srv/agents"), Repo: "someone/fork@dev", Copy: map[string]bool{"antigravity": false, "claude": true}}
	if err := Save(path, want); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Load = %+v, want %+v", got, want)
	}

	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("directory holds %d entries, want only config.json (no temporary files)", len(entries))
	}
}

func TestLoadFillsDefaultRepo(t *testing.T) {
	path := writeConfig(t, `{"store": `+strconv.Quote(testenv.Path("/srv/agents"))+`}`)
	cfg, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !reflect.DeepEqual(cfg, Config{Store: testenv.Path("/srv/agents"), Repo: DefaultRepo}) {
		t.Fatalf("Load = %+v", cfg)
	}
}

func TestLoadRejectsInvalidFiles(t *testing.T) {
	cases := map[string]struct {
		contents string
		wantErr  string
	}{
		"malformed":      {`{"store":`, "parse config"},
		"unknown field":  {`{"stores": "/srv"}`, "unknown field"},
		"relative store": {`{"store": "agents"}`, "store must be an absolute path: agents"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tc.contents))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Load error = %v, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func writeConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(contents), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
