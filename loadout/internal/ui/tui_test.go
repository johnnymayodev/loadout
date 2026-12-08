package ui

import (
	"errors"
	"fmt"
	"image/color"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
)

// The model tests drive Update with key messages and assert on the model
// state and View() content, without a terminal. Assertions run on the view
// with style sequences stripped so they read like the screen.

var ansiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func viewText(m interface{ View() tea.View }) string {
	return ansiPattern.ReplaceAllString(m.View().Content, "")
}

// flatText is the view without styles or line breaks, for assertions that
// must survive lipgloss word wrapping.
func flatText(m interface{ View() tea.View }) string {
	return strings.ReplaceAll(viewText(m), "\n", "")
}

func testContext(t *testing.T) harness.Context {
	t.Helper()
	home := t.TempDir()
	ctx, err := harness.BuildContext(func(key string) (string, bool) {
		if key == "HOME" {
			return home, true
		}
		return "", false
	}, home, "")
	if err != nil {
		t.Fatal(err)
	}
	return ctx
}

// testHarnesses returns three harnesses whose targets all sit in ctx's home,
// so nothing is installed and nothing touches the real filesystem.
func testHarnesses(ctx harness.Context) []harness.Harness {
	return []harness.Harness{
		{ID: "alpha", Name: "Alpha", Target: filepath.Join(ctx.Home, "alpha", "AGENTS.md"), Executables: []string{"alpha"}},
		{ID: "beta", Name: "Beta", Target: filepath.Join(ctx.Home, "beta", "AGENTS.md"), Executables: []string{"beta"}},
		{ID: "gamma", Name: "Gamma", Target: filepath.Join(ctx.Home, "gamma", "AGENTS.md"), Executables: []string{"gamma"}},
	}
}

func keyUp() tea.KeyPressMsg    { return tea.KeyPressMsg{Code: tea.KeyUp} }
func keyDown() tea.KeyPressMsg  { return tea.KeyPressMsg{Code: tea.KeyDown} }
func keyLeft() tea.KeyPressMsg  { return tea.KeyPressMsg{Code: tea.KeyLeft} }
func keyEnter() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyEnter} }
func keyEsc() tea.KeyPressMsg   { return tea.KeyPressMsg{Code: tea.KeyEscape} }
func keySpace() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "} }
func keyCtrlC() tea.KeyPressMsg { return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl} }
func keyRune(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// assertQuits fails unless cmd exits the program with a QuitMsg.
func assertQuits(t *testing.T, cmd tea.Cmd) {
	t.Helper()
	if cmd == nil {
		t.Fatal("no quit command returned")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("command returned %T, want tea.QuitMsg", cmd())
	}
}

func TestWizardAdaptsToBackgroundColor(t *testing.T) {
	matrix, ctx := testMatrix(t)
	m := newMatrixWizard(t, matrix, ctx)

	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}})
	if m.dark {
		t.Error("white background reported as dark")
	}
	m.Update(tea.BackgroundColorMsg{Color: color.RGBA{R: 0x10, G: 0x10, B: 0x10, A: 0xff}})
	if !m.dark {
		t.Error("dark background reported as light")
	}
}

func TestEmptyMatrixVariantsAreRecoverable(t *testing.T) {
	ctx := testContext(t)
	harnesses := testHarnesses(ctx)
	cases := []struct {
		name        string
		matrix      *SkillsMatrix
		wantNothing bool
		wantHarness bool
	}{
		{name: "nil", matrix: nil, wantNothing: true},
		{name: "no rows", matrix: &SkillsMatrix{Harnesses: harnesses}, wantNothing: true},
		{name: "no harnesses", matrix: &SkillsMatrix{Skills: []string{"alpha"}}, wantHarness: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := wrapWizard(WizardFlow{Ctx: ctx, Matrix: tc.matrix})
			if m.step != stepMatrix {
				t.Fatalf("step = %v, want the matrix", m.step)
			}
			flat := flatText(m)
			if tc.wantNothing && !strings.Contains(flat, "Nothing installed in ~/.loadout. Download items in the Catalog") {
				t.Errorf("view missing the nothing-installed hint:\n%s", viewText(m))
			}
			if tc.wantHarness && (!strings.Contains(flat, "No supported harnesses were detected.") || !strings.Contains(flat, "Use --all")) {
				t.Errorf("matrix view missing the harness hint:\n%s", viewText(m))
			}

			for _, key := range []tea.KeyPressMsg{keyUp(), keyDown(), keyLeft(), keyRight(), keySpace(), keyRune('a'), keyRune('n'), keyRune('s'), keyRune('c')} {
				if _, cmd := m.Update(key); cmd != nil {
					t.Fatalf("%v quit an empty matrix", key)
				}
			}
			_, cmd := m.Update(keyEsc())
			assertQuits(t, cmd)

			// Enter on the empty matrix reports no changes rather than
			// panicking or starting a zero-length plan.
			fresh := wrapWizard(WizardFlow{Ctx: ctx, Matrix: tc.matrix})
			_, cmd = fresh.Update(keyEnter())
			assertQuits(t, cmd)
			if !fresh.noChanges || fresh.cancelled {
				t.Fatalf("noChanges = %v, cancelled = %v; want no changes", fresh.noChanges, fresh.cancelled)
			}
		})
	}
}

// instructionsMatrix is testMatrix with the instructions row on top; the
// second harness has no instructions target.
func instructionsMatrix(t *testing.T) (*SkillsMatrix, harness.Context) {
	t.Helper()
	matrix, ctx := testMatrix(t)
	matrix.Skills = append([]string{InstructionsRow}, matrix.Skills...)
	for i, h := range matrix.Harnesses {
		cell := MatrixCell{Skill: InstructionsRow, HarnessID: h.ID, HarnessName: h.Name, Source: ctx.SourceFile, State: harness.Absent}
		if i == 0 {
			cell.Target = h.Target
		} else {
			cell.Unavailable = h.Name + " has no global instructions file."
		}
		matrix.Cells[cell.Key()] = cell
	}
	return matrix, ctx
}

func TestMatrixInstructionsRow(t *testing.T) {
	matrix, ctx := instructionsMatrix(t)
	m := newMatrixWizard(t, matrix, ctx)
	view := viewText(m)
	if !strings.Contains(view, "AGENTS.global.md") {
		t.Fatalf("view does not label the instructions row:\n%s", view)
	}
	if strings.Contains(flatText(m), "Download it in the Catalog tab") {
		t.Errorf("installed instructions still show the download hint:\n%s", view)
	}

	m.Update(keySpace())
	if !m.MatrixSelection()[skill.CellKey(InstructionsRow, matrix.Harnesses[0].ID)] {
		t.Fatal("space did not select the instructions cell")
	}

	m.Update(keyRight())
	if !strings.Contains(viewText(m), "AGENTS.global.md "+matrix.Harnesses[1].Name+" · "+matrix.Harnesses[1].Name+" has no global instructions file.") {
		t.Errorf("details line does not explain the unavailable cell:\n%s", viewText(m))
	}
	m.Update(keySpace())
	if m.MatrixSelection()[skill.CellKey(InstructionsRow, matrix.Harnesses[1].ID)] {
		t.Fatal("an unavailable instructions cell was selected")
	}
}

func TestMatrixInstructionsMissingHint(t *testing.T) {
	matrix, ctx := testMatrix(t)
	m := wrapWizard(WizardFlow{Ctx: ctx, Matrix: matrix, InstructionsMissing: true})
	flat := flatText(m)
	if !strings.Contains(flat, "AGENTS.global.md is not in the store. Download it in the Catalog") {
		t.Errorf("view missing the instructions hint:\n%s", viewText(m))
	}
	if !strings.Contains(flat, "alpha") {
		t.Errorf("the hint replaced the skills:\n%s", viewText(m))
	}
}

func TestWizardErrorView(t *testing.T) {
	ctx := testContext(t)
	m := wrapWizard(WizardFlow{Ctx: ctx, Error: errors.New("store manifest is broken")})
	if m.step != stepError {
		t.Fatalf("step = %v, want the error", m.step)
	}
	flat := flatText(m)
	for _, want := range []string{"Cannot prepare this view.", "error: store manifest is broken"} {
		if !strings.Contains(flat, want) {
			t.Errorf("error view missing %q:\n%s", want, viewText(m))
		}
	}
	for _, key := range []tea.KeyPressMsg{keyUp(), keySpace(), keyEnter()} {
		if _, cmd := m.Update(key); cmd != nil {
			t.Fatalf("%v quit the error view", key)
		}
	}
	_, cmd := m.Update(keyEsc())
	assertQuits(t, cmd)
}

func TestConfirmModel(t *testing.T) {
	newModel := func() *ConfirmModel {
		return NewConfirmModel("Apply plan:\n  Create these symlinks")
	}

	t.Run("enter confirms", func(t *testing.T) {
		m := newModel()
		_, cmd := m.Update(keyEnter())
		assertQuits(t, cmd)
		if !m.Confirmed || m.Cancelled {
			t.Fatalf("Confirmed = %v, Cancelled = %v; want Confirmed only", m.Confirmed, m.Cancelled)
		}
	})

	for _, tc := range []struct {
		name string
		key  tea.KeyPressMsg
	}{
		{name: "esc", key: keyEsc()},
		{name: "ctrl+c", key: keyCtrlC()},
	} {
		t.Run(tc.name+" cancels", func(t *testing.T) {
			m := newModel()
			_, cmd := m.Update(tc.key)
			assertQuits(t, cmd)
			if m.Confirmed || !m.Cancelled {
				t.Fatalf("Confirmed = %v, Cancelled = %v; want Cancelled only", m.Confirmed, m.Cancelled)
			}
		})
	}

	t.Run("unescaped view shows the plan and the apply prompt", func(t *testing.T) {
		m := newModel()
		if !m.View().AltScreen {
			t.Error("confirm view is not declared as an alternate screen view")
		}
		view := viewText(m)
		if !strings.Contains(view, "Apply plan:") || !strings.Contains(view, "Apply this plan?") {
			t.Errorf("view is missing the plan or the apply prompt:\n%s", view)
		}
		if !strings.Contains(view, "enter apply") || !strings.Contains(view, "esc cancel") {
			t.Errorf("view is missing the key help:\n%s", view)
		}
	})

	t.Run("a tall plan scrolls and keeps the apply prompt on screen", func(t *testing.T) {
		var plan strings.Builder
		plan.WriteString("Link plan:")
		for i := 1; i <= 30; i++ {
			fmt.Fprintf(&plan, "\n    ~/target-%02d -> ~/.loadout/AGENTS.global.md", i)
		}
		m := NewConfirmModel(plan.String())
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})

		view := viewText(m)
		if rows := strings.Count(view, "\n") + 1; rows > 24 {
			t.Errorf("view is %d rows tall, want at most 24:\n%s", rows, view)
		}
		if !strings.Contains(view, "Apply this plan?") || !strings.Contains(view, "lines 1-9 of") {
			t.Errorf("view is missing the apply prompt or the scroll position:\n%s", view)
		}
		if strings.Contains(view, "target-30") {
			t.Errorf("the last plan line is visible before scrolling:\n%s", view)
		}

		for i := 0; i < 40; i++ {
			m.Update(keyDown())
		}
		if view := viewText(m); !strings.Contains(view, "target-30") {
			t.Errorf("scrolling down did not reach the last plan line:\n%s", view)
		}
		m.Update(keyUp())
		if m.offset == 0 {
			t.Error("up at the end moved to the top instead of one line")
		}
	})

	t.Run("help toggles", func(t *testing.T) {
		m := newModel()
		m.Update(keyRune('?'))
		if !m.help.ShowAll {
			t.Error("? did not switch to the full help")
		}
	})
}
