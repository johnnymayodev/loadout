package catalog

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
)

func TestWindowsMaterializeRejectsUnsafeFileNames(t *testing.T) {
	for _, name := range []string{"SKILL.md:stream", "NUL"} {
		src := &Source{fsys: fstest.MapFS{
			"skills/global/why/SKILL.md": {Data: []byte("# why\n"), Mode: 0o644},
			"skills/global/why/" + name:  {Data: []byte("x"), Mode: 0o644},
		}}
		dst := filepath.Join(t.TempDir(), "why")
		if err := src.Materialize(mustCatalog(t, src)[0], dst); err == nil {
			t.Errorf("Materialize wrote a file named %q", name)
		}
		if data, err := os.ReadFile(filepath.Join(dst, "SKILL.md")); err == nil && string(data) != "# why\n" {
			t.Errorf("SKILL.md = %q", data)
		}
	}
}
