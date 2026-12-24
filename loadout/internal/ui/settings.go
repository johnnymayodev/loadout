package ui

import (
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// SettingsField identifies one Settings row; the order is the rows' order.
type SettingsField int

const (
	// SettingStore is the store path.
	SettingStore SettingsField = iota
	// SettingRepo is the source repository.
	SettingRepo
	// SettingCopy lists the harnesses that hold copies instead of symlinks.
	SettingCopy
)

var settingsLabels = []string{"Store", "Repo ", "Copy "}

// SettingsFlow configures the Settings tab. It is rebuilt after every apply.
type SettingsFlow struct {
	Store      string // the store's display path
	Repo       string // the saved repository
	ConfigPath string // where the settings are saved, for display

	// Harnesses are the choices of the Copy picker, in display order: the
	// detected harnesses, or all of them with --all.
	Harnesses []CopyChoice

	// Warning explains why the store should move, or is "".
	Warning string
	// Note explains a flag that overrides the saved repository this run.
	Note string
	// Where is the source the Catalog downloads from. When it changes after
	// an apply, the Catalog downloads it again.
	Where string

	// Review validates an edited value and returns its review. ok is false
	// when the value is unchanged; err is shown under the input. For
	// SettingCopy, value is the picked harness IDs, comma-separated, or
	// "none".
	Review func(field SettingsField, value string) (review Review, ok bool, err error)
}

// CopyChoice is one harness in the Copy picker.
type CopyChoice struct {
	ID   string
	Name string
	Copy bool // the harness holds copies now
}

// copyValue lists the IDs of the harnesses that hold copies, or "none".
func copyValue(choices []CopyChoice, copies func(CopyChoice) bool) string {
	var ids []string
	for _, c := range choices {
		if copies(c) {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

// Settings key bindings.
var keyEdit = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "edit"))

// settingsKeys is the Settings tab's help layout.
type settingsKeys struct{}

func (settingsKeys) ShortHelp() []key.Binding {
	return []key.Binding{keyMove, keyEdit, keyTabNext, keyQuitTabs, keyHelp}
}

func (settingsKeys) groups() []helpGroup {
	return []helpGroup{
		navigateGroup(helpSettings),
		actionsGroup(helpEdit),
	}
}

// editKeys is the help layout while a Settings value is being edited.
type editKeys struct{}

func (editKeys) ShortHelp() []key.Binding  { return []key.Binding{keyReview, keyCancel} }
func (editKeys) FullHelp() [][]key.Binding { return [][]key.Binding{{keyReview, keyCancel}} }

// pickKeys is the help layout while the Copy picker is open.
type pickKeys struct{}

func (pickKeys) ShortHelp() []key.Binding {
	return []key.Binding{keyMove, keyToggle, keyReview, keyCancel}
}
func (pickKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{{keyMove, keyToggle, keyReview, keyCancel}}
}

func (m *tabsModel) settingsValue(field SettingsField) string {
	switch field {
	case SettingStore:
		return m.settings.Store
	case SettingCopy:
		return copyValue(m.settings.Harnesses, func(c CopyChoice) bool { return c.Copy })
	}
	return m.settings.Repo
}

func (m *tabsModel) updateSettings(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keyHelp):
		m.help.ShowAll = !m.help.ShowAll
	case key.Matches(msg, keyUpward):
		m.settingsRow = (m.settingsRow + len(settingsLabels) - 1) % len(settingsLabels)
	case key.Matches(msg, keyDownward):
		m.settingsRow = (m.settingsRow + 1) % len(settingsLabels)
	case key.Matches(msg, keyEdit) && m.settings.Review != nil && SettingsField(m.settingsRow) == SettingCopy:
		m.picking = true
		m.inputErr = ""
		m.pickCursor = 0
		m.picked = make(map[string]bool, len(m.settings.Harnesses))
		for _, c := range m.settings.Harnesses {
			m.picked[c.ID] = c.Copy
		}
	case key.Matches(msg, keyEdit) && m.settings.Review != nil:
		m.editing = true
		m.inputErr = ""
		_, inner := cardLayout(m.width)
		m.input.SetWidth(inner - 10)
		m.input.SetValue(m.settingsValue(SettingsField(m.settingsRow)))
		m.input.CursorEnd()
		return m, m.input.Focus()
	}
	return m, nil
}

// updateSettingsInput handles a key while a value is being edited: enter
// reviews it, esc cancels, and every other key edits it.
func (m *tabsModel) updateSettingsInput(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keyCancel):
		m.stopEditing()
		return m, nil
	case key.Matches(msg, keyReview):
		review, ok, err := m.settings.Review(SettingsField(m.settingsRow), m.input.Value())
		if err != nil {
			m.inputErr = err.Error()
			return m, nil
		}
		m.stopEditing()
		if !ok {
			m.status = statusNoChanges
			return m, nil
		}
		m.review = review
		m.reviewOffset = 0
		m.screen = screenReview
		return m, nil
	}
	m.inputErr = ""
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *tabsModel) stopEditing() {
	m.editing = false
	m.inputErr = ""
	m.input.Blur()
}

// updateSettingsPicker handles a key while the Copy picker is open: arrows
// move, space toggles the focused harness, enter reviews the picks, and esc
// cancels.
func (m *tabsModel) updateSettingsPicker(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	n := len(m.settings.Harnesses)
	switch {
	case key.Matches(msg, keyCancel):
		m.stopPicking()
	case key.Matches(msg, keyUpward) && n > 0:
		m.pickCursor = (m.pickCursor + n - 1) % n
	case key.Matches(msg, keyDownward) && n > 0:
		m.pickCursor = (m.pickCursor + 1) % n
	case key.Matches(msg, keyToggle) && n > 0:
		id := m.settings.Harnesses[m.pickCursor].ID
		m.picked[id] = !m.picked[id]
		m.inputErr = ""
	case key.Matches(msg, keyReview):
		value := copyValue(m.settings.Harnesses, func(c CopyChoice) bool { return m.picked[c.ID] })
		review, ok, err := m.settings.Review(SettingCopy, value)
		if err != nil {
			m.inputErr = err.Error()
			return m, nil
		}
		m.stopPicking()
		if !ok {
			m.status = statusNoChanges
			return m, nil
		}
		m.review = review
		m.reviewOffset = 0
		m.screen = screenReview
	}
	return m, nil
}

func (m *tabsModel) stopPicking() {
	m.picking = false
	m.picked = nil
	m.inputErr = ""
}

// pickerLines renders the Copy picker: one checkbox per harness, or a hint
// when there are none.
func (m *tabsModel) pickerLines(t theme, inner int) []string {
	if len(m.settings.Harnesses) == 0 {
		return []string{t.faint.Width(inner).Render(noHarnessHint)}
	}
	lines := make([]string, 0, len(m.settings.Harnesses))
	for i, c := range m.settings.Harnesses {
		box := "[ ]"
		if m.picked[c.ID] {
			box = "[x]"
		}
		text := box + " " + c.Name + " (" + c.ID + ")"
		if i == m.pickCursor {
			lines = append(lines, t.bar.Render(padRight(truncateCell("    ❯ "+text, inner), inner)))
		} else {
			lines = append(lines, "      "+text)
		}
	}
	return lines
}

// settingsSections renders the Settings tab: the rows, then the warning,
// the input error, the flag note, and where the settings are saved.
func (m *tabsModel) settingsSections(t theme, inner int) []string {
	var sections []string
	for i, label := range settingsLabels {
		switch {
		case i == m.settingsRow && m.editing:
			sections = append(sections, t.accent.Render("❯ ")+label+"  "+m.input.View())
		case i == m.settingsRow && m.picking:
			sections = append(sections, t.accent.Render("❯ ")+label+"  "+t.faint.Render("space toggles copying for a harness"))
			sections = append(sections, m.pickerLines(t, inner)...)
		case i == m.settingsRow:
			sections = append(sections, t.bar.Render(padRight(truncateCell("❯ "+label+"  "+m.settingsValue(SettingsField(i)), inner), inner)))
		default:
			sections = append(sections, "  "+label+"  "+m.settingsValue(SettingsField(i)))
		}
	}
	if m.inputErr != "" {
		sections = append(sections, "", t.danger.Width(inner).Render("error: "+m.inputErr))
	}
	if m.settings.Warning != "" {
		sections = append(sections, "", t.danger.Width(inner).Render(m.settings.Warning))
	}
	if m.settings.Note != "" {
		sections = append(sections, "", t.faint.Width(inner).Render(m.settings.Note))
	}
	if m.settings.ConfigPath != "" {
		sections = append(sections, "", t.faint.Width(inner).Render("Saved in "+m.settings.ConfigPath))
	}
	return sections
}
