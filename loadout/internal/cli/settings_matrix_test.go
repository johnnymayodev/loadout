package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

func TestMatrixSettingsRow(t *testing.T) {
	ctx, _ := matrixFixture(t)
	path, _ := store.ItemPath(ctx.Store, store.SettingsID)
	target := filepath.Join(ctx.Home, ".claude", "settings.json")
	for file, content := range map[string]string{path: `{"attribution": {"commit": ""}}`, target: `{"a": 1}`} {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	hash, err := store.Hash(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveManifest(ctx.Store, store.Manifest{Items: []store.Entry{{ID: store.SettingsID, Source: "local:test", Hash: hash}}}); err != nil {
		t.Fatal(err)
	}
	key := skill.CellKey(ui.SettingsRow, "claude")
	load := func() (ui.WizardFlow, ui.MatrixCell) {
		t.Helper()
		flow := harnessesFlow(ctx, true)
		if flow.Error != nil {
			t.Fatal(flow.Error)
		}
		return flow, flow.Matrix.Cells[key]
	}

	flow, cell := load()
	if !cell.Selectable() || cell.State != harness.Absent {
		t.Fatalf("cell before linking = %+v", cell)
	}
	// Only Claude Code takes these settings, even when a selection names
	// every harness.
	everywhere := make(map[string]bool)
	for _, h := range ctx.Harnesses {
		other := flow.Matrix.Cells[skill.CellKey(ui.SettingsRow, h.ID)]
		everywhere[other.Key()] = true
		if h.ID != "claude" && (other.Selectable() || other.Unavailable == "" || h.Settings != "") {
			t.Errorf("%s takes Claude Code settings: %+v", h.ID, other)
		}
	}
	review, ok, err := flow.Review(everywhere)
	if err != nil || !ok || !strings.HasPrefix(review.Text, "Settings plan: ~/.claude/settings.json") || strings.Count(review.Text, "Settings plan:") != 1 {
		t.Fatalf("review = %q, %v, %v", review.Text, ok, err)
	}
	if err := review.Apply(io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != `{"a": 1, "attribution": {"commit": ""}}` {
		t.Errorf("merged file = %s", got)
	}

	flow, cell = load()
	if cell.State != harness.Managed || cell.Stale || !flow.Matrix.Initial[key] {
		t.Errorf("cell after linking = %+v", cell)
	}
	if _, ok, _ := flow.Review(map[string]bool{key: true}); ok {
		t.Error("an unchanged selection has something to review")
	}
	if review, ok, err = flow.Review(map[string]bool{}); err != nil || !ok {
		t.Fatalf("deselecting: %v, %v", ok, err)
	}
	if err := review.Apply(io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(target); string(got) != `{"a": 1}` {
		t.Errorf("file after unlinking = %s", got)
	}

	if err := os.WriteFile(target, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, cell = load(); cell.Selectable() || !strings.Contains(cell.Problem, "not valid JSON") {
		t.Errorf("cell of a broken file = %+v", cell)
	}
}
