package ui

import (
	"fmt"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
)

func testMatrix(t *testing.T) (*SkillsMatrix, harness.Context) {
	t.Helper()
	ctx := testContext(t)
	harnesses := testHarnesses(ctx)
	m := &SkillsMatrix{
		Skills:    []string{"alpha", "beta"},
		Harnesses: harnesses,
		Cells:     make(map[string]MatrixCell),
		Initial:   make(map[string]bool),
	}
	for _, skill := range m.Skills {
		for _, h := range harnesses {
			cell := MatrixCell{
				Skill:       skill,
				HarnessID:   h.ID,
				HarnessName: h.Name,
				Source:      ctx.Store + "/skills/global/" + skill,
				Target:      h.SkillsDir + "/" + skill,
				State:       harness.Absent,
			}
			m.Cells[cell.Key()] = cell
		}
	}
	return m, ctx
}

func skillsReview(record *map[string]bool) func(map[string]bool) (Review, bool, error) {
	return func(selection map[string]bool) (Review, bool, error) {
		if record != nil {
			*record = selection
		}
		return Review{
			Text:  "Apply plan:\n  Create these symlinks",
			Apply: func(io.Writer, io.Writer) error { return nil },
		}, true, nil
	}
}

func newMatrixWizard(t *testing.T, matrix *SkillsMatrix, ctx harness.Context) *testWizard {
	t.Helper()
	return wrapWizard(WizardFlow{
		Ctx:    ctx,
		Matrix: matrix,
		Review: skillsReview(nil),
	})
}

// testWizard drives a wizard the way the Harnesses tab does and reports
// the end of a step as a quit, so tests can run it like a program.
type testWizard struct{ *wizard }

func wrapWizard(flow WizardFlow) *testWizard {
	w := newWizard(flow)
	w.extraLines = 1 // the wrapped help line
	return &testWizard{w}
}

func (m *testWizard) Init() tea.Cmd { return nil }

func (m *testWizard) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.setDark(msg.IsDark())
	case tea.WindowSizeMsg:
		m.setSize(msg.Width, msg.Height)
	case tea.KeyPressMsg:
		m.handleKey(msg)
		if m.cancelled || m.applied || m.noChanges || m.err != nil {
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m *testWizard) View() tea.View {
	pad, inner := cardLayout(m.width)
	t := newTheme(m.dark)
	subtitle, sections := m.content(t, inner)
	var keys shortHelp = harnessKeys{}
	if m.step == stepReview {
		keys = reviewKeys{}
	}
	return tea.NewView(t.card(pad, inner, subtitle, sections, wrappedHelp(t, m.help, keys, inner)))
}

func keyRight() tea.KeyPressMsg  { return tea.KeyPressMsg{Code: tea.KeyRight} }
func keyPgDown() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyPgDown} }

func TestMatrixToggleIndependent(t *testing.T) {
	matrix, ctx := testMatrix(t)
	m := newMatrixWizard(t, matrix, ctx)

	m.Update(keySpace()) // alpha/alpha
	m.Update(keyRight())
	m.Update(keySpace()) // alpha/beta only
	if got := m.MatrixSelection(); len(got) != 2 || !got[skill.CellKey("alpha", "alpha")] || !got[skill.CellKey("alpha", "beta")] {
		t.Fatalf("selection = %v, want alpha/alpha and alpha/beta", got)
	}
	if m.MatrixSelection()[skill.CellKey("beta", "alpha")] {
		t.Fatal("toggling one cell selected another")
	}

	m.Update(keyDown())
	m.Update(keySpace()) // beta/beta
	if got := m.MatrixSelection(); !got[skill.CellKey("beta", "beta")] || got[skill.CellKey("beta", "alpha")] {
		t.Fatalf("selection = %v, want beta/beta only on the second row", got)
	}
	if !strings.Contains(viewText(m), "✓") {
		t.Errorf("view does not show selected markers:\n%s", viewText(m))
	}
}

func TestMatrixSelectAllSkipsConflictsAndUnavailable(t *testing.T) {
	matrix, ctx := testMatrix(t)
	alpha := matrix.Cells[skill.CellKey("alpha", "alpha")]
	alpha.State = harness.Path
	matrix.Cells[alpha.Key()] = alpha
	beta := matrix.Cells[skill.CellKey("beta", "beta")]
	beta.Unavailable = "reserved"
	matrix.Cells[beta.Key()] = beta

	m := newMatrixWizard(t, matrix, ctx)
	m.Update(keyRune('a'))
	selection := m.MatrixSelection()
	if selection[alpha.Key()] || selection[beta.Key()] {
		t.Fatalf("selection = %v, conflicts and unavailable cells must be skipped", selection)
	}
	if !selection[skill.CellKey("alpha", "beta")] || !selection[skill.CellKey("beta", "alpha")] {
		t.Fatalf("selection = %v, want the four selectable cells", selection)
	}

	m.Update(keyRune('n'))
	if len(m.MatrixSelection()) != 0 {
		t.Fatal("n did not clear the matrix")
	}
}

func TestMatrixRowAndColumnToggle(t *testing.T) {
	matrix, ctx := testMatrix(t)
	conflict := matrix.Cells[skill.CellKey("beta", "beta")]
	conflict.State = harness.Path
	matrix.Cells[conflict.Key()] = conflict

	m := newMatrixWizard(t, matrix, ctx)
	m.Update(keyRune('s')) // alpha to every harness
	if got := m.MatrixSelection(); len(got) != len(matrix.Harnesses) {
		t.Fatalf("selection = %v, want alpha in every harness", got)
	}
	m.Update(keyRune('s')) // all selected already: clear the row
	if got := m.MatrixSelection(); len(got) != 0 {
		t.Fatalf("selection = %v, second s should clear the row", got)
	}

	m.Update(keyRight())
	m.Update(keyRune('c')) // every item to beta, skipping the conflict
	got := m.MatrixSelection()
	if len(got) != 1 || !got[skill.CellKey("alpha", "beta")] {
		t.Fatalf("selection = %v, want alpha/beta only", got)
	}
	m.Update(keyRune('c'))
	if got := m.MatrixSelection(); len(got) != 0 {
		t.Fatalf("selection = %v, second c should clear the column", got)
	}
}

func TestMatrixReservedManagedCellCanBeDeselected(t *testing.T) {
	matrix, ctx := testMatrix(t)
	cell := matrix.Cells[skill.CellKey("alpha", "alpha")]
	cell.State = harness.Managed
	cell.Unavailable = "reserved"
	matrix.Cells[cell.Key()] = cell
	matrix.Initial[cell.Key()] = true

	m := newMatrixWizard(t, matrix, ctx)
	if !m.MatrixSelection()[cell.Key()] {
		t.Fatal("managed reserved cell should start selected for cleanup")
	}
	m.Update(keySpace())
	if m.MatrixSelection()[cell.Key()] {
		t.Fatal("managed reserved cell could not be deselected")
	}
}

func TestMatrixScrollingReachesEveryCell(t *testing.T) {
	ctx := testContext(t)
	harnesses := testHarnesses(ctx)
	matrix := &SkillsMatrix{Harnesses: harnesses, Cells: make(map[string]MatrixCell), Initial: make(map[string]bool)}
	for i := 0; i < 30; i++ {
		skill := fmt.Sprintf("skill-%02d", i)
		matrix.Skills = append(matrix.Skills, skill)
		for _, h := range harnesses {
			cell := MatrixCell{Skill: skill, HarnessID: h.ID, HarnessName: h.Name, Target: h.SkillsDir + "/" + skill, State: harness.Absent}
			matrix.Cells[cell.Key()] = cell
		}
	}

	m := newMatrixWizard(t, matrix, ctx)
	m.width = 50
	m.height = 16
	for i := 0; i < 25; i++ {
		m.Update(keyDown())
	}
	if !strings.Contains(viewText(m), "skill-25") {
		t.Fatalf("scrolled view does not show a later skill:\n%s", viewText(m))
	}
	for i := 0; i < 2; i++ {
		m.Update(keyRight())
	}
	if !strings.Contains(flatText(m), "Gamma") {
		t.Fatalf("horizontally scrolled view does not focus the last harness:\n%s", viewText(m))
	}
	if !strings.Contains(flatText(m), "skill-25 Gamma") {
		t.Fatalf("details line missing the focused cell:\n%s", viewText(m))
	}

	// Every row and column pair remains reachable.
	for row := 0; row < len(matrix.Skills); row++ {
		m.matrixRow = row
		for col := 0; col < len(matrix.Harnesses); col++ {
			m.matrixCol = col
			if !strings.Contains(viewText(m), matrix.Skills[row]) {
				t.Fatalf("row %d is not visible at col %d", row, col)
			}
		}
	}
}

func TestMatrixReviewAndBack(t *testing.T) {
	matrix, ctx := testMatrix(t)
	var reviewed map[string]bool
	m := wrapWizard(WizardFlow{Ctx: ctx, Matrix: matrix, Review: skillsReview(&reviewed)})

	m.Update(keySpace())
	_, cmd := m.Update(keyEnter())
	if cmd != nil {
		t.Fatal("entering review should not quit")
	}
	if m.step != stepReview {
		t.Fatalf("step = %v, want review", m.step)
	}
	if len(reviewed) != 1 || !reviewed[skill.CellKey("alpha", "alpha")] {
		t.Fatalf("reviewed = %v", reviewed)
	}

	_, cmd = m.Update(keyEsc())
	if cmd != nil || m.cancelled || m.step != stepMatrix {
		t.Fatalf("esc should return to the matrix; cmd = %v, step = %v", cmd != nil, m.step)
	}
	if !m.MatrixSelection()[skill.CellKey("alpha", "alpha")] {
		t.Fatal("selection was lost on the way back")
	}

	_, cmd = m.Update(keyEsc())
	assertQuits(t, cmd)
	if !m.cancelled {
		t.Fatal("esc on the matrix did not cancel")
	}
}

func TestReviewScrolling(t *testing.T) {
	matrix, ctx := testMatrix(t)
	var lines []string
	for i := 0; i < 40; i++ {
		lines = append(lines, fmt.Sprintf("line %02d", i))
	}
	m := wrapWizard(WizardFlow{
		Ctx:    ctx,
		Matrix: matrix,
		Review: func(map[string]bool) (Review, bool, error) {
			return Review{Text: strings.Join(lines, "\n"), Apply: func(io.Writer, io.Writer) error { return nil }}, true, nil
		},
	})
	m.Update(keySpace())
	m.Update(keyEnter())
	m.width = 60
	m.height = 18

	view := viewText(m)
	if !strings.Contains(view, "line 00") {
		t.Fatalf("review does not start at the first line:\n%s", view)
	}
	if !strings.Contains(view, "lines 1-") {
		t.Errorf("review is missing the scroll indicator:\n%s", view)
	}

	m.Update(keyPgDown())
	if view := viewText(m); strings.Contains(view, "line 00") {
		t.Errorf("pgdown did not scroll the review:\n%s", view)
	}
	for i := 0; i < 40; i++ {
		m.Update(keyPgDown())
	}
	view = viewText(m)
	if !strings.Contains(view, "line 39") {
		t.Errorf("pgdown did not reach the end of the review:\n%s", view)
	}
	if rows := strings.Count(view, "\n") + 1; rows > m.height {
		t.Errorf("review is %d rows tall, want at most %d:\n%s", rows, m.height, view)
	}
	if !strings.Contains(view, "Apply this plan?") {
		t.Errorf("review lost the apply prompt while scrolling:\n%s", view)
	}
}

func TestReviewLinesCacheInvalidates(t *testing.T) {
	matrix, ctx := testMatrix(t)
	m := wrapWizard(WizardFlow{
		Ctx:    ctx,
		Matrix: matrix,
		Review: func(map[string]bool) (Review, bool, error) {
			return Review{Text: "first plan line\nsecond plan line", Apply: func(io.Writer, io.Writer) error { return nil }}, true, nil
		},
	})
	m.Update(keySpace())
	m.Update(keyEnter())
	if m.step != stepReview {
		t.Fatalf("step = %v, want review", m.step)
	}

	first := m.reviewLines()
	second := m.reviewLines()
	if len(first) == 0 || len(second) == 0 {
		t.Fatal("review lines are empty")
	}
	if &first[0] != &second[0] {
		t.Error("an unchanged review re-wrapped instead of using the cache")
	}

	m.width += 10
	_ = m.reviewLines()
	if m.reviewLinesWidth != m.width {
		t.Error("a resize did not refresh the review-line cache")
	}
	m.dark = !m.dark
	_ = m.reviewLines()
	if m.reviewLinesDark != m.dark {
		t.Error("a theme change did not refresh the review-line cache")
	}

	m.review.Text = "a different plan"
	got := strings.Join(m.reviewLines(), "\n")
	if !strings.Contains(got, "a different plan") {
		t.Errorf("a new review was not rendered:\n%s", got)
	}
	if &first[0] == &m.reviewLines()[0] {
		t.Error("a new review reused the old cache")
	}
}

func TestReviewScrollClamps(t *testing.T) {
	matrix, ctx := testMatrix(t)
	m := wrapWizard(WizardFlow{
		Ctx:    ctx,
		Matrix: matrix,
		Review: func(map[string]bool) (Review, bool, error) {
			return Review{Text: "only one line", Apply: func(io.Writer, io.Writer) error { return nil }}, true, nil
		},
	})
	m.Update(keySpace())
	m.Update(keyEnter())
	m.Update(keyPgDown())
	if m.reviewOffset != 0 {
		t.Fatalf("reviewOffset = %d, want 0 for a short plan", m.reviewOffset)
	}
}

func TestMatrixHelp(t *testing.T) {
	matrix, ctx := testMatrix(t)
	m := newMatrixWizard(t, matrix, ctx)
	short := viewText(m)
	for _, want := range []string{"space toggle", "enter review", "q quit", "? all keys"} {
		if !strings.Contains(short, want) {
			t.Errorf("short help missing %q:\n%s", want, short)
		}
	}
	m.Update(keyRune('?'))
	full := viewText(m)
	for _, want := range []string{"Navigate", "Select", "Actions", "space  toggle cell", "s      toggle row", "c      toggle column", "a      select all", "n      select none", "?      close help"} {
		if !strings.Contains(full, want) {
			t.Errorf("full help missing %q:\n%s", want, full)
		}
	}
}

func TestSkillsTable(t *testing.T) {
	matrix, ctx := testMatrix(t)
	cell := matrix.Cells[skill.CellKey("alpha", "alpha")]
	cell.State = harness.Managed
	matrix.Cells[cell.Key()] = cell
	conflict := matrix.Cells[skill.CellKey("beta", "beta")]
	conflict.State = harness.Path
	matrix.Cells[conflict.Key()] = conflict
	unavailable := matrix.Cells[skill.CellKey("beta", "gamma")]
	unavailable.Unavailable = "reserved"
	matrix.Cells[unavailable.Key()] = unavailable

	table, err := RenderSkillsTable(*matrix, ctx, map[string]bool{cell.Key(): true})
	if err != nil {
		t.Fatalf("RenderSkillsTable: %v", err)
	}
	for _, want := range []string{
		"Skills in " + harness.DisplayPath(ctx.Store, ctx.Home),
		"alpha",
		"beta",
		"✓",
		"!",
		"–",
		"Legend: ✓ managed",
		"existing path; not overwritten",
		"reserved",
	} {
		if !strings.Contains(table, want) {
			t.Errorf("table missing %q:\n%s", want, table)
		}
	}
}

func TestSkillsTableEmpty(t *testing.T) {
	ctx := testContext(t)
	table, err := RenderSkillsTable(SkillsMatrix{}, ctx, nil)
	if err != nil {
		t.Fatalf("RenderSkillsTable: %v", err)
	}
	if !strings.Contains(table, "(no shared skills)") || !strings.Contains(table, "Skills in ~/.loadout") {
		t.Errorf("empty table = %q", table)
	}
}

func TestMatrixStatusCounts(t *testing.T) {
	matrix, ctx := testMatrix(t)
	managed := matrix.Cells[skill.CellKey("alpha", "alpha")]
	managed.State = harness.Managed
	matrix.Cells[managed.Key()] = managed
	unselected := matrix.Cells[skill.CellKey("beta", "beta")]
	unselected.State = harness.Managed
	matrix.Cells[unselected.Key()] = unselected

	m := newMatrixWizard(t, matrix, ctx)
	m.Update(keySpace()) // keep alpha/alpha
	m.Update(keyRight())
	m.Update(keyRight())
	m.Update(keySpace()) // create alpha/gamma
	status := m.matrixStatus()
	for _, want := range []string{"Selected 2 of 6", "create 1", "remove 1"} {
		if !strings.Contains(status, want) {
			t.Errorf("status = %q, missing %q", status, want)
		}
	}
}

func TestMatrixUsesWindowHeight(t *testing.T) {
	matrix, ctx := testMatrix(t)
	m := newMatrixWizard(t, matrix, ctx)
	m.Update(tea.WindowSizeMsg{Width: 82, Height: 20})
	if m.height != 20 {
		t.Fatalf("height = %d, want 20", m.height)
	}
}

func TestSettingsStateDescribesTheMerge(t *testing.T) {
	for want, tc := range map[string]struct {
		cell     MatrixCell
		selected bool
	}{
		"not merged": {MatrixCell{State: harness.Absent}, false},
		"will be merged (1 conflict(s) left alone)": {MatrixCell{State: harness.Absent, Conflicts: 1}, true},
		"merged":                      {MatrixCell{State: harness.Managed}, true},
		"out of sync; will be merged": {MatrixCell{State: harness.Managed, Stale: true}, true},
		"will be removed":             {MatrixCell{State: harness.Managed}, false},
		"not valid JSON":              {MatrixCell{State: harness.Path, Problem: "not valid JSON"}, false},
	} {
		if got := settingsState(tc.cell, tc.selected); got != want {
			t.Errorf("settingsState(%+v, %v) = %q, want %q", tc.cell, tc.selected, got, want)
		}
	}
}

func TestSettingsEntryIsNotASkill(t *testing.T) {
	m := newTabs(TabsFlow{Catalog: CatalogFlow{Source: testSource(t)}, Entries: []CatalogEntry{
		{ID: SettingsRow, Name: SettingsRow, Group: "settings"},
	}})
	if len(m.enabledSkills()) != 0 || len(m.allSkills()) != 0 {
		t.Error("the settings file counts as a skill")
	}
	m.toggle(m.entries[0])
	if m.marks[SettingsRow] != markInstall || len(m.enabledSkills()) != 0 {
		t.Errorf("marks after toggling = %v", m.marks)
	}
}
