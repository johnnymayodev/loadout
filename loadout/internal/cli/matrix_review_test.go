package cli

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
	"github.com/johnnymayodev/loadout/loadout/internal/testenv"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

func matrixFixture(t *testing.T) (harness.Context, ui.SkillsMatrix) {
	t.Helper()
	home := t.TempDir()
	env := map[string]string{"HOME": home, "PATH": "/nonexistent", "CODEX_HOME": filepath.Join(home, ".codex")}
	ctx, err := harness.BuildContext(func(k string) (string, bool) { v, ok := env[k]; return v, ok }, home, "")
	if err != nil {
		t.Fatal(err)
	}
	if ctx, err = ctx.WithCopy(testenv.LinkModes(harness.IDs(ctx.Harnesses))); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ctx.Store, "skills", "go", "why"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ctx.SourceFile, []byte("# instructions\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skills := []skill.Skill{{Name: "why", SourceDir: filepath.Join(ctx.Store, "skills", "go", "why")}}
	matrix, err := buildSkillsMatrix(ctx, true, skills, ctx.Harnesses)
	if err != nil {
		t.Fatal(err)
	}
	return ctx, matrix
}

func TestBuildSkillsMatrixInstructionsRow(t *testing.T) {
	_, matrix := matrixFixture(t)
	if len(matrix.Skills) != 2 || matrix.Skills[0] != ui.InstructionsRow || matrix.Skills[1] != "why" {
		t.Fatalf("rows = %q, want the instructions row, then why", matrix.Skills)
	}
	cursor, _ := matrix.Cell(ui.InstructionsRow, "cursor")
	if cursor.Unavailable != "Cursor has no global instructions file." || cursor.Selectable() {
		t.Errorf("cursor instructions cell = %+v, want unavailable", cursor)
	}
	claude, _ := matrix.Cell(ui.InstructionsRow, "claude")
	if claude.Unavailable != "" || !claude.Selectable() {
		t.Errorf("claude instructions cell = %+v, want selectable", claude)
	}
}

func TestMatrixReview(t *testing.T) {
	testenv.NeedsSymlinks(t)
	ctx, matrix := matrixFixture(t)
	review := matrixReview(matrix, ctx)

	if _, ok, err := review(map[string]bool{}); err != nil || ok {
		t.Fatalf("empty selection: ok = %v, err = %v; want no changes", ok, err)
	}

	got, ok, err := review(map[string]bool{skill.CellKey("why", "claude"): true})
	if err != nil || !ok {
		t.Fatalf("skill only: ok = %v, err = %v", ok, err)
	}
	if strings.Contains(got.Text, "Instructions plan:") || !strings.HasPrefix(got.Text, "Skills plan:\n") {
		t.Errorf("skill-only review = %q, want only the skills plan", got.Text)
	}

	selected := map[string]bool{
		skill.CellKey(ui.InstructionsRow, "claude"): true,
		skill.CellKey("why", "claude"):              true,
	}
	got, ok, err = review(selected)
	if err != nil || !ok {
		t.Fatalf("both: ok = %v, err = %v", ok, err)
	}
	if !strings.HasPrefix(got.Text, "Instructions plan:\n") || !strings.Contains(got.Text, "\n\nSkills plan:\n") {
		t.Errorf("review = %q, want the instructions plan, then the skills plan", got.Text)
	}
	if err := got.Apply(io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
	for target, source := range map[string]string{
		filepath.Join(ctx.Home, ".claude", "CLAUDE.md"):     ctx.SourceFile,
		filepath.Join(ctx.Home, ".claude", "skills", "why"): filepath.Join(ctx.Store, "skills", "go", "why"),
	} {
		if dest, err := os.Readlink(target); err != nil || dest != source {
			t.Errorf("%s -> %q, %v; want %s", target, dest, err, source)
		}
	}
}
