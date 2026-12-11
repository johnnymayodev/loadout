package ui

import (
	"strings"
	"testing"

	"github.com/johnnymayodev/loadout/loadout/internal/skill"
)

// depEntries: user requires base (both installed), solo requires extra
// (neither installed), and needy requires a skill the catalog lacks.
func depEntries() []CatalogEntry {
	return []CatalogEntry{
		{ID: "skills/dev/base", Name: "base", Group: "dev", Installed: true, Usage: "Base usage."},
		{ID: "skills/dev/extra", Name: "extra", Group: "dev"},
		{ID: "skills/dev/needy", Name: "needy", Group: "dev", Requires: []string{"gone"}},
		{ID: "skills/dev/solo", Name: "solo", Group: "dev", Usage: "Say solo to run it.", Requires: []string{"extra"}},
		{ID: "skills/dev/user", Name: "user", Group: "dev", Installed: true, Requires: []string{"base"}},
	}
}

func depTabs(t *testing.T) *tabsModel {
	t.Helper()
	m := newTestTabs(t, &tabsRecorder{}, WizardFlow{})
	m.entries = depEntries()
	return m
}

func focus(t *testing.T, m *tabsModel, name string) {
	t.Helper()
	for i, e := range m.entries {
		if e.Name == name {
			m.cursor = i
			return
		}
	}
	t.Fatalf("no entry %q", name)
}

func TestCatalogSelectsRequiredSkills(t *testing.T) {
	m := depTabs(t)
	focus(t, m, "solo")
	press(m, keySpace())
	assertMarks(t, m.marks, map[string]mark{
		"skills/dev/solo":  markInstall,
		"skills/dev/extra": markInstall,
	})
	if !strings.Contains(m.status, "Also selected extra (for solo)") {
		t.Errorf("status = %q", m.status)
	}

	focus(t, m, "extra")
	press(m, keySpace())
	if m.marks["skills/dev/extra"] != markInstall || !strings.Contains(m.status, "extra is required by solo") {
		t.Errorf("deselecting a required download: marks %v, status %q", m.marks, m.status)
	}

	focus(t, m, "needy")
	press(m, keySpace())
	if m.marks["skills/dev/needy"] != markNone || !strings.Contains(m.status, "Can't select needy: it requires gone") {
		t.Errorf("selecting a skill with a missing requirement: marks %v, status %q", m.marks, m.status)
	}
}

func TestCatalogKeepsRequiredSkills(t *testing.T) {
	m := depTabs(t)
	focus(t, m, "base")
	press(m, keySpace())
	if len(m.marks) != 0 || !strings.Contains(m.status, "base is required by user; deselect it first.") {
		t.Fatalf("deleting a required skill: marks %v, status %q", m.marks, m.status)
	}

	focus(t, m, "user")
	press(m, keySpace())
	focus(t, m, "base")
	press(m, keySpace())
	assertMarks(t, m.marks, map[string]mark{
		"skills/dev/user": markDelete,
		"skills/dev/base": markDelete,
	})

	// Re-selecting user brings base back.
	focus(t, m, "user")
	press(m, keySpace())
	if len(m.marks) != 0 {
		t.Errorf("marks = %v, want none", m.marks)
	}
}

func TestCatalogBulkSelectionWithRequirements(t *testing.T) {
	m := depTabs(t)
	press(m, keyRune('a'))
	assertMarks(t, m.marks, map[string]mark{
		"skills/dev/solo":  markInstall,
		"skills/dev/extra": markInstall,
	})
	if !strings.Contains(m.status, "Can't select needy") {
		t.Errorf("status = %q", m.status)
	}

	press(m, keyRune('n'))
	assertMarks(t, m.marks, map[string]mark{
		"skills/dev/base": markDelete,
		"skills/dev/user": markDelete,
	})
}

func TestCatalogUsagePopup(t *testing.T) {
	m := depTabs(t)
	focus(t, m, "solo")
	press(m, keyRune('h'))
	view := viewText(m)
	for _, want := range []string{"Say solo to run it.", "Requires: extra", "any key to close"} {
		if !strings.Contains(view, want) {
			t.Errorf("popup missing %q:\n%s", want, view)
		}
	}
	press(m, keySpace()) // closes without toggling
	if m.usage || len(m.marks) != 0 {
		t.Errorf("after closing: usage=%v marks=%v", m.usage, m.marks)
	}
	if strings.Contains(viewText(m), "Say solo to run it.") {
		t.Error("popup still shown after a key")
	}

	focus(t, m, "base")
	press(m, keyRune('h'))
	view = viewText(m)
	if !strings.Contains(view, "Base usage.") || !strings.Contains(view, "Required by: user") {
		t.Errorf("popup for base:\n%s", view)
	}
	press(m, keyRune('q'))

	focus(t, m, "extra")
	press(m, keyRune('h'))
	if !strings.Contains(viewText(m), "No usage notes for this skill.") {
		t.Errorf("popup without usage:\n%s", viewText(m))
	}
}

func TestMatrixLinksRequiredSkills(t *testing.T) {
	matrix, ctx := testMatrix(t)
	matrix.Requires = skill.Requires{"alpha": {"beta"}}
	// beta cannot be linked into gamma.
	cell, _ := matrix.Cell("beta", "gamma")
	cell.Unavailable = "reserved"
	matrix.Cells[cell.Key()] = cell
	m := newMatrixWizard(t, matrix, ctx)

	m.Update(keySpace()) // alpha/alpha
	if got := m.MatrixSelection(); !got[skill.CellKey("alpha", "alpha")] || !got[skill.CellKey("beta", "alpha")] || len(got) != 2 {
		t.Fatalf("selection = %v, want alpha and beta in alpha", got)
	}
	if !strings.Contains(m.status, "Also selected beta (for alpha)") {
		t.Errorf("status = %q", m.status)
	}

	m.Update(keyDown())
	m.Update(keySpace()) // beta/alpha is required
	if !m.MatrixSelection()[skill.CellKey("beta", "alpha")] || !strings.Contains(m.status, "beta is required by alpha in Alpha") {
		t.Errorf("unlinking a required skill: selection %v, status %q", m.MatrixSelection(), m.status)
	}

	m.Update(keyUp())
	m.Update(keyRight())
	m.Update(keyRight())
	m.Update(keySpace()) // alpha/gamma needs beta/gamma, which is unavailable
	if m.MatrixSelection()[skill.CellKey("alpha", "gamma")] || !strings.Contains(m.status, "Can't select alpha") {
		t.Errorf("linking with an unavailable requirement: selection %v, status %q", m.MatrixSelection(), m.status)
	}

	m.Update(keyRune('n'))
	m.Update(keyRune('a'))
	sel := m.MatrixSelection()
	if sel[skill.CellKey("alpha", "gamma")] || !sel[skill.CellKey("alpha", "beta")] || !sel[skill.CellKey("beta", "beta")] {
		t.Errorf("select all = %v", sel)
	}

	// Clearing a row keeps beta where alpha stays linked; clearing alpha then frees it.
	m.Update(keyDown())
	m.Update(keyRune('s'))
	if !m.MatrixSelection()[skill.CellKey("beta", "alpha")] || !strings.Contains(m.status, "Kept beta (for alpha)") {
		t.Errorf("clearing the beta row: selection %v, status %q", m.MatrixSelection(), m.status)
	}
}
