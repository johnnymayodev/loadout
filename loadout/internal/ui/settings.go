package ui

import (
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
	Copy       string // the harness IDs that hold copies, comma-separated
	ConfigPath string // where both are saved, for display

	// Warning explains why the store should move, or is "".
	Warning string
	// Note explains a flag that overrides the saved repository this run.
	Note string
	// Where is the source the Catalog downloads from. When it changes after
	// an apply, the Catalog downloads it again.
	Where string

	// Review validates an edited value and returns its review. ok is false
	// when the value is unchanged; err is shown under the input.
	Review func(field SettingsField, value string) (review Review, ok bool, err error)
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

func (m *tabsModel) settingsValue(field SettingsField) string {
	switch field {
	case SettingStore:
		return m.settings.Store
	case SettingCopy:
		return m.settings.Copy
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

// settingsSections renders the Settings tab: the rows, then the warning,
// the input error, the flag note, and where the settings are saved.
func (m *tabsModel) settingsSections(t theme, inner int) []string {
	var sections []string
	for i, label := range settingsLabels {
		switch {
		case i == m.settingsRow && m.editing:
			sections = append(sections, t.accent.Render("❯ ")+label+"  "+m.input.View())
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
