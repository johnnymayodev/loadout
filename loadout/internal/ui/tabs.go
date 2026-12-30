package ui

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// The tabbed program behind bare loadout: a Catalog tab that downloads,
// updates, and deletes store items, a Harnesses tab that hosts the
// item-by-harness matrix, and a Settings tab for the store path and the
// source repository. Every reviewed plan is applied inside
// the program, which then shows the result and returns to the refreshed tab.

// Tab identifies one tab; the order is the tab bar's order.
type Tab int

const (
	// TabCatalog downloads, updates, and deletes store items.
	TabCatalog Tab = iota
	// TabHarnesses links installed items into harnesses.
	TabHarnesses
	// TabSettings changes the store path and the source repository.
	TabSettings
)

var tabNames = []string{"Catalog", "Harnesses", "Settings"}

// CatalogEntry is one row of the Catalog tab.
type CatalogEntry struct {
	ID    string
	Name  string
	Group string // "instructions" or "settings" for those files

	Installed   bool
	Update      bool // the source has different content
	NotInSource bool // installed, but the source no longer offers it
	LocalEdits  bool
	Unmanaged   bool   // not installed, but its path exists in the store
	Unavailable string // why it cannot be downloaded; "" when it can

	// Usage is how to use the skill, from its SKILL.md metadata.
	Usage string
	// Requires names the skills this one needs (source and store copies).
	Requires []string
}

// CatalogRequest is the pending Catalog marks, as item IDs.
type CatalogRequest struct {
	Install, Update, Delete []string
}

// CatalogFlow configures the Catalog tab.
type CatalogFlow struct {
	// Where names the source while it loads or is offline.
	Where string
	// Store is the store's display path, for an empty offline list.
	Store string

	// Source is the open source, when it was opened before the program
	// started. Otherwise Fetch downloads it in the background.
	Source *catalog.Source
	Fetch  func() (*catalog.Source, error)

	// Entries lists the rows: the source's items merged with the installed
	// ones, or the installed ones alone when src is nil.
	Entries func(src *catalog.Source) ([]CatalogEntry, error)

	// Review turns the marks into a review. ok is false when they lead to no
	// changes.
	Review func(src *catalog.Source, req CatalogRequest) (review Review, ok bool, err error)
}

// TabsFlow configures one run of the tabbed program.
type TabsFlow struct {
	Catalog CatalogFlow
	// Entries are the Catalog rows when the program starts.
	Entries []CatalogEntry
	// Harnesses builds the Harnesses tab. It runs at start and after every
	// apply, so the tab always shows the current links.
	Harnesses func() WizardFlow
	// Settings builds the Settings tab. It runs at start and after every
	// apply.
	Settings func() SettingsFlow
	// Start is the tab shown first.
	Start Tab
}

// TabsResult is what the program applied, for the caller to print after it
// exits.
type TabsResult struct {
	Outputs []string // each apply's output, in order
	Failed  bool     // an apply failed
}

// RunTabs runs the tabbed program. input, when non-nil, becomes Bubble Tea's
// input reader; the caller owns and closes it.
func RunTabs(flow TabsFlow, input io.Reader) (TabsResult, error) {
	m := newTabs(flow)
	if err := runProgram(m, input); err != nil {
		return TabsResult{}, err
	}
	if m.err != nil {
		return TabsResult{}, m.err
	}
	return TabsResult{Outputs: m.outputs, Failed: m.failed}, nil
}

// Tab-level key bindings.
var (
	keyTabNext   = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next"))
	keyTabPrev   = key.NewBinding(key.WithKeys("shift+tab"))
	keyTabJump   = key.NewBinding(key.WithKeys("1", "2", "3"))
	keyQuitTabs  = key.NewBinding(key.WithKeys("q", "esc", "ctrl+c"), key.WithHelp("q", "quit"))
	keyReset     = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "reset"))
	keyGroup     = key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "toggle group"))
	keyUpdate    = key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "update"))
	keyUpdateAll = key.NewBinding(key.WithKeys("U"), key.WithHelp("U", "update all"))
	keyAnyBack   = key.NewBinding(key.WithKeys("any"), key.WithHelp("any key", "back"))
	keyUsage     = key.NewBinding(key.WithKeys("h"), key.WithHelp("h", "how to use"))
	keyAnyClose  = key.NewBinding(key.WithKeys("any"), key.WithHelp("any key", "close"))
)

// Help-only bindings for the tabs' full help: wording that reads under a
// group title. They never match a key; the bindings above do.
var (
	helpItems     = key.NewBinding(key.WithHelp("↑/↓", "items"))
	helpHarnesses = key.NewBinding(key.WithHelp("←/→", "harnesses"))
	helpSettings  = key.NewBinding(key.WithHelp("↑/↓", "settings"))
	helpCell      = key.NewBinding(key.WithHelp("space", "toggle cell"))
	helpRow       = key.NewBinding(key.WithHelp("s", "toggle row"))
	helpColumn    = key.NewBinding(key.WithHelp("c", "toggle column"))
	helpCatalog   = key.NewBinding(key.WithHelp("space", "download or delete"))
	helpEdit      = key.NewBinding(key.WithHelp("enter", "edit setting"))
	helpTabNext   = key.NewBinding(key.WithHelp("tab", "next tab"))
	helpTabPrev   = key.NewBinding(key.WithHelp("shift+tab", "previous tab"))
	helpTabJump   = key.NewBinding(key.WithHelp("1-3", "jump to tab"))
	helpClose     = key.NewBinding(key.WithHelp("?", "close help"))
)

// helpGroup is one titled column of a tab's full help.
type helpGroup struct {
	title string
	keys  []key.Binding
}

// navigateGroup is a tab's movement keys followed by the tab switches.
func navigateGroup(move ...key.Binding) helpGroup {
	return helpGroup{"Navigate", append(move, helpTabNext, helpTabPrev, helpTabJump)}
}

// actionsGroup is a tab's own action keys followed by quit and help.
func actionsGroup(actions ...key.Binding) helpGroup {
	return helpGroup{"Actions", append(actions, keyQuitTabs, helpClose)}
}

// catalogKeys is the Catalog tab's help layout.
type catalogKeys struct{}

func (catalogKeys) ShortHelp() []key.Binding {
	return []key.Binding{keyMove, keyToggle, keyUpdate, keyUpdateAll, keyUsage, keyReview, keyTabNext, keyQuitTabs, keyHelp}
}

func (catalogKeys) groups() []helpGroup {
	return []helpGroup{
		navigateGroup(helpItems, keyUsage),
		{"Select", []key.Binding{helpCatalog, keyGroup, keyAll, keyNone, keyUpdate, keyUpdateAll}},
		actionsGroup(keyReview, keyReset),
	}
}

// usageKeys is the usage popup's help layout.
type usageKeys struct{}

func (usageKeys) ShortHelp() []key.Binding  { return []key.Binding{keyAnyClose} }
func (usageKeys) FullHelp() [][]key.Binding { return [][]key.Binding{{keyAnyClose}} }

// harnessKeys is the Harnesses tab's help layout.
type harnessKeys struct{}

func (harnessKeys) ShortHelp() []key.Binding {
	return []key.Binding{keyMove, keyMoveCells, keyToggle, keyReview, keyTabNext, keyQuitTabs, keyHelp}
}

func (harnessKeys) groups() []helpGroup {
	return []helpGroup{
		navigateGroup(helpItems, helpHarnesses),
		{"Select", []key.Binding{helpCell, helpRow, helpColumn, keyAll, keyNone}},
		actionsGroup(keyReview, keyReset),
	}
}

// resultKeys is the result screen's help layout.
type resultKeys struct{}

func (resultKeys) ShortHelp() []key.Binding  { return []key.Binding{keyAnyBack} }
func (resultKeys) FullHelp() [][]key.Binding { return [][]key.Binding{{keyAnyBack}} }

// Status lines shown under a tab until the next key.
const (
	statusNoChanges = "No changes to review."
	statusBlocked   = "Review (enter) or reset (r) pending changes before switching tabs."
	statusQuit      = "Unapplied changes. Press q again to quit."
)

// mark is a pending Catalog change for one row.
type mark int

const (
	markNone mark = iota
	markInstall
	markUpdate
	markDelete
)

// catalogLoadedMsg carries the background download's result.
type catalogLoadedMsg struct {
	where   string // the source it downloaded; a stale download is ignored
	src     *catalog.Source
	entries []CatalogEntry
	offline error // the download failed
	err     error // the download worked but the rows could not be listed
}

// tabsScreen is what the current tab shows.
type tabsScreen int

const (
	screenTab tabsScreen = iota
	screenReview
	screenResult
)

type tabsModel struct {
	flow   TabsFlow
	tab    Tab
	screen tabsScreen
	help   help.Model
	dark   bool
	width  int
	height int

	// Catalog tab.
	loading bool
	src     *catalog.Source
	offline error
	listErr error
	entries []CatalogEntry
	marks   map[string]mark
	cursor  int
	usage   bool // the focused row's usage popup is open

	review       Review
	reviewOffset int

	// Harnesses tab.
	harness *wizard

	// Settings tab.
	settings    SettingsFlow
	settingsRow int
	editing     bool
	input       textinput.Model
	inputErr    string
	picking     bool            // the Copy picker is open
	pickCursor  int             // the focused harness in the picker
	picked      map[string]bool // harness ID → copies, while picking

	result       string
	resultFailed bool

	status    string
	quitArmed bool

	outputs []string
	failed  bool
	err     error
}

func newTabs(flow TabsFlow) *tabsModel {
	m := &tabsModel{
		flow:    flow,
		tab:     flow.Start,
		help:    help.New(),
		dark:    true,
		width:   80,
		height:  24,
		src:     flow.Catalog.Source,
		loading: flow.Catalog.Source == nil && flow.Catalog.Fetch != nil,
		entries: flow.Entries,
		marks:   make(map[string]mark),
	}
	m.harness = m.newHarness()
	if flow.Settings != nil {
		m.settings = flow.Settings()
	}
	m.input = textinput.New()
	m.input.Prompt = ""
	applyInputStyles(&m.input, m.dark)
	applyHelpStyles(&m.help, m.dark)
	return m
}

// newHarness builds the Harnesses tab from fresh data.
func (m *tabsModel) newHarness() *wizard {
	flow := WizardFlow{}
	if m.flow.Harnesses != nil {
		flow = m.flow.Harnesses()
	}
	w := newWizard(flow)
	w.extraLines = 3 // the tab bar, the status line, and a wrapped help line
	w.setDark(m.dark)
	w.setSize(m.width, m.height)
	return w
}

func (m *tabsModel) Init() tea.Cmd {
	if !m.loading {
		return tea.RequestBackgroundColor
	}
	return tea.Batch(tea.RequestBackgroundColor, m.fetch())
}

// fetch downloads the Catalog source in the background.
func (m *tabsModel) fetch() tea.Cmd {
	fetch, entries, where := m.flow.Catalog.Fetch, m.flow.Catalog.Entries, m.flow.Catalog.Where
	return func() tea.Msg {
		src, err := fetch()
		if err != nil {
			return catalogLoadedMsg{where: where, offline: err}
		}
		rows, err := entries(src)
		return catalogLoadedMsg{where: where, src: src, entries: rows, err: err}
	}
}

func (m *tabsModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		applyHelpStyles(&m.help, m.dark)
		applyInputStyles(&m.input, m.dark)
		m.harness.setDark(m.dark)
		return m, nil
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		m.harness.setSize(msg.Width, msg.Height)
		return m, nil
	case catalogLoadedMsg:
		if msg.where != m.flow.Catalog.Where {
			return m, nil
		}
		m.loading = false
		m.offline = msg.offline
		m.listErr = msg.err
		if msg.offline == nil && msg.err == nil {
			m.src = msg.src
			m.entries = msg.entries
			m.cursor = 0
		}
		return m, nil
	case tea.KeyPressMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *tabsModel) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	armed := m.quitArmed
	m.quitArmed = false
	m.status = ""

	if m.screen == screenResult {
		m.screen = screenTab
		return m, m.reload()
	}
	if m.usage {
		m.usage = false
		return m, nil
	}
	if m.screen == screenReview {
		return m.updateReview(msg, armed)
	}
	if m.tab == TabSettings && m.editing {
		if msg.String() == "ctrl+c" {
			return m.requestQuit(armed)
		}
		return m.updateSettingsInput(msg)
	}
	if m.tab == TabSettings && m.picking {
		if msg.String() == "ctrl+c" {
			return m.requestQuit(armed)
		}
		return m.updateSettingsPicker(msg)
	}

	atTop := m.tab != TabHarnesses || m.harness.step != stepReview
	if atTop {
		switch {
		case key.Matches(msg, keyQuitTabs):
			return m.requestQuit(armed)
		case key.Matches(msg, keyTabNext):
			return m.switchTab((m.tab + 1) % Tab(len(tabNames)))
		case key.Matches(msg, keyTabPrev):
			return m.switchTab((m.tab + Tab(len(tabNames)) - 1) % Tab(len(tabNames)))
		case key.Matches(msg, keyTabJump):
			return m.switchTab(Tab(msg.String()[0] - '1'))
		}
	}
	switch m.tab {
	case TabCatalog:
		return m.updateCatalog(msg)
	case TabSettings:
		return m.updateSettings(msg)
	}
	return m.updateHarness(msg, armed, atTop)
}

// pending reports whether the current tab has unapplied changes.
func (m *tabsModel) pending() bool {
	switch m.tab {
	case TabCatalog:
		return len(m.marks) > 0
	case TabHarnesses:
		return m.harness.pending()
	}
	return false
}

func (m *tabsModel) requestQuit(armed bool) (tea.Model, tea.Cmd) {
	if !armed && (len(m.marks) > 0 || m.harness.pending()) {
		m.status = statusQuit
		m.quitArmed = true
		return m, nil
	}
	return m, tea.Quit
}

func (m *tabsModel) switchTab(tab Tab) (tea.Model, tea.Cmd) {
	if tab == m.tab {
		return m, nil
	}
	if m.pending() {
		m.status = statusBlocked
		return m, nil
	}
	m.tab = tab
	return m, nil
}

// selectable reports whether the Catalog rows take marks: not while loading
// or after a listing error.
func (m *tabsModel) selectable() bool {
	return !m.loading && m.listErr == nil && len(m.entries) > 0
}

func (m *tabsModel) updateCatalog(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keyHelp):
		m.help.ShowAll = !m.help.ShowAll
		return m, nil
	case key.Matches(msg, keyReview):
		return m.reviewCatalog()
	case key.Matches(msg, keyReset):
		m.marks = make(map[string]mark)
		return m, nil
	}
	if len(m.entries) == 0 {
		return m, nil
	}
	if key.Matches(msg, keyUsage) {
		m.usage = !m.loading && m.listErr == nil
		return m, nil
	}
	switch {
	case key.Matches(msg, keyUpward):
		m.cursor = (m.cursor + len(m.entries) - 1) % len(m.entries)
	case key.Matches(msg, keyDownward):
		m.cursor = (m.cursor + 1) % len(m.entries)
	case !m.selectable():
	case key.Matches(msg, keyToggle):
		m.toggle(m.entries[m.cursor])
	case key.Matches(msg, keyGroup):
		m.toggleGroup(m.entries[m.cursor].Group)
	case key.Matches(msg, keyAll):
		m.selectEntries(m.entries)
	case key.Matches(msg, keyNone):
		m.deselectEntries(m.entries)
	case key.Matches(msg, keyUpdate):
		e := m.entries[m.cursor]
		switch m.marks[e.ID] {
		case markUpdate:
			delete(m.marks, e.ID)
		case markNone:
			if m.updatable(e) {
				m.markUpdates([]CatalogEntry{e})
			}
		}
	case key.Matches(msg, keyUpdateAll):
		var updates []CatalogEntry
		for _, e := range m.entries {
			if m.marks[e.ID] == markNone && m.updatable(e) {
				updates = append(updates, e)
			}
		}
		m.markUpdates(updates)
	}
	return m, nil
}

// markUpdates marks entries to update, along with downloads of any skills
// their new versions require. An update whose requirement cannot be
// downloaded is left unmarked.
func (m *tabsModel) markUpdates(entries []CatalogEntry) {
	set := m.enabledSkills()
	added := make(map[string]string)
	var blocked []skill.Need
	for _, e := range entries {
		if isFile(e) {
			m.marks[e.ID] = markUpdate
			continue
		}
		next, more, refused := m.requires().Enable(set, []string{e.Name}, m.canEnable)
		if len(refused) > 0 {
			blocked = append(blocked, refused...)
			continue
		}
		m.marks[e.ID] = markUpdate
		set = next
		for name, by := range more {
			added[name] = by
		}
	}
	m.applySkills(set)
	m.status = dependencyStatus(added, nil, blocked)
}

func (m *tabsModel) updatable(e CatalogEntry) bool {
	return m.src != nil && e.Installed && e.Update
}

// toggle flips a row between its current state and a download or delete.
// A skill brings the skills it requires along, and a skill that another
// selected skill requires stays selected.
func (m *tabsModel) toggle(e CatalogEntry) {
	if !isFile(e) {
		switch {
		case m.entrySelected(e):
			m.deselectEntries([]CatalogEntry{e})
		case m.entrySelectable(e):
			m.selectEntries([]CatalogEntry{e})
		}
		return
	}
	switch {
	case e.Installed && m.marks[e.ID] == markDelete:
		delete(m.marks, e.ID)
	case e.Installed:
		m.marks[e.ID] = markDelete
	case m.marks[e.ID] == markInstall:
		delete(m.marks, e.ID)
	case m.src != nil && e.Unavailable == "":
		m.marks[e.ID] = markInstall
	}
}

func (m *tabsModel) entrySelectable(e CatalogEntry) bool {
	return e.Installed || (m.src != nil && e.Unavailable == "")
}

func (m *tabsModel) entrySelected(e CatalogEntry) bool {
	if e.Installed {
		return m.marks[e.ID] != markDelete
	}
	return m.marks[e.ID] == markInstall
}

// selectEntries selects every selectable entry, with the skills each one
// requires. A skill whose requirement cannot be downloaded stays unselected.
func (m *tabsModel) selectEntries(entries []CatalogEntry) {
	set := m.enabledSkills()
	chosen := make(map[string]bool)
	added := make(map[string]string)
	var blocked []skill.Need
	for _, e := range entries {
		if isFile(e) {
			switch {
			case e.Installed && m.marks[e.ID] == markDelete:
				delete(m.marks, e.ID)
			case !e.Installed && m.src != nil && e.Unavailable == "":
				m.marks[e.ID] = markInstall
			}
			continue
		}
		if m.entrySelected(e) || !m.entrySelectable(e) {
			continue
		}
		next, more, refused := m.requires().Enable(set, []string{e.Name}, m.canEnable)
		if len(refused) > 0 {
			blocked = append(blocked, refused...)
			continue
		}
		set = next
		chosen[e.Name] = true
		for name, by := range more {
			added[name] = by
		}
	}
	for name := range chosen {
		delete(added, name)
	}
	m.applySkills(set)
	m.status = dependencyStatus(added, nil, blocked)
}

// deselectEntries deselects every entry, except skills that a selected
// skill still requires.
func (m *tabsModel) deselectEntries(entries []CatalogEntry) {
	var names []string
	for _, e := range entries {
		if isFile(e) {
			switch {
			case e.Installed:
				m.marks[e.ID] = markDelete
			case m.marks[e.ID] == markInstall:
				delete(m.marks, e.ID)
			}
			continue
		}
		if m.entrySelected(e) {
			names = append(names, e.Name)
		}
	}
	if len(names) == 0 {
		return
	}
	set := m.enabledSkills()
	next, kept := m.requires().Disable(set, names)
	m.applySkills(next)
	if len(names) == 1 && kept[names[0]] != "" {
		m.status = fmt.Sprintf("%s is required by %s; deselect %s first.",
			names[0], joinNames(m.requires().Dependents(next, names[0])), pronoun(m.requires().Dependents(next, names[0])))
		return
	}
	m.status = dependencyStatus(nil, kept, nil)
}

// isFile reports whether e is the instructions or settings file rather than
// a skill. Files require nothing and nothing requires them.
func isFile(e CatalogEntry) bool { return e.Group == "instructions" || e.ID == store.SettingsID }

// requires maps each skill row's name to the skills it requires.
func (m *tabsModel) requires() skill.Requires {
	r := make(skill.Requires)
	for _, e := range m.entries {
		if !isFile(e) && len(e.Requires) > 0 {
			r[e.Name] = e.Requires
		}
	}
	return r
}

// enabledSkills is the names of the skills that will be in the store once
// the marks apply.
func (m *tabsModel) enabledSkills() map[string]bool {
	set := make(map[string]bool)
	for _, e := range m.entries {
		if !isFile(e) && m.entrySelected(e) {
			set[e.Name] = true
		}
	}
	return set
}

// canEnable reports whether the named skill can be selected: it is a row
// that is installed or can be downloaded.
func (m *tabsModel) canEnable(name string) bool {
	for _, e := range m.entries {
		if !isFile(e) && e.Name == name && m.entrySelectable(e) {
			return true
		}
	}
	return false
}

// applySkills sets the skill marks so exactly the skills in set will be in
// the store. An update mark stays on a skill that remains.
func (m *tabsModel) applySkills(set map[string]bool) {
	for _, e := range m.entries {
		if isFile(e) {
			continue
		}
		want := set[e.Name]
		switch {
		case e.Installed && want && m.marks[e.ID] == markDelete:
			delete(m.marks, e.ID)
		case e.Installed && !want:
			m.marks[e.ID] = markDelete
		case !e.Installed && want && m.src != nil && e.Unavailable == "":
			m.marks[e.ID] = markInstall
		case !e.Installed && !want && m.marks[e.ID] == markInstall:
			delete(m.marks, e.ID)
		}
	}
}

// dependencyStatus explains what a selection change did because of
// required skills: skills it added, skills it kept, and selections it
// refused.
func dependencyStatus(added, kept map[string]string, blocked []skill.Need) string {
	var parts []string
	if len(added) > 0 {
		parts = append(parts, "Also selected "+skill.DescribeNeeds(added)+".")
	}
	if len(kept) > 0 {
		parts = append(parts, "Kept "+skill.DescribeNeeds(kept)+".")
	}
	if len(blocked) > 0 {
		b := blocked[0]
		parts = append(parts, fmt.Sprintf("Can't select %s: it requires %s, which is not available.", b.By, b.Name))
	}
	return strings.Join(parts, " ")
}

// joinNames renders names as "a", "a and b", or "a, b, and c".
func joinNames(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + ", and " + names[len(names)-1]
}

func pronoun(names []string) string {
	if len(names) == 1 {
		return "it"
	}
	return "them"
}

func (m *tabsModel) toggleGroup(group string) {
	var groupEntries []CatalogEntry
	selectable, selected := 0, 0
	for _, e := range m.entries {
		if e.Group != group {
			continue
		}
		groupEntries = append(groupEntries, e)
		if m.entrySelectable(e) {
			selectable++
			if m.entrySelected(e) {
				selected++
			}
		}
	}
	if selectable == 0 {
		return
	}
	if selected == selectable {
		m.deselectEntries(groupEntries)
	} else {
		m.selectEntries(groupEntries)
	}
}

func (m *tabsModel) request() CatalogRequest {
	var req CatalogRequest
	for _, e := range m.entries {
		switch m.marks[e.ID] {
		case markInstall:
			req.Install = append(req.Install, e.ID)
		case markUpdate:
			req.Update = append(req.Update, e.ID)
		case markDelete:
			req.Delete = append(req.Delete, e.ID)
		}
	}
	return req
}

func (m *tabsModel) reviewCatalog() (tea.Model, tea.Cmd) {
	if len(m.marks) == 0 || m.flow.Catalog.Review == nil {
		m.status = statusNoChanges
		return m, nil
	}
	review, ok, err := m.flow.Catalog.Review(m.src, m.request())
	if err != nil {
		m.err = err
		return m, tea.Quit
	}
	if !ok {
		m.status = statusNoChanges
		return m, nil
	}
	m.review = review
	m.reviewOffset = 0
	m.screen = screenReview
	return m, nil
}

// updateReview handles the Catalog and Settings review screen.
func (m *tabsModel) updateReview(msg tea.KeyPressMsg, armed bool) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, keyApply):
		m.apply(m.review)
	case key.Matches(msg, keyBack):
		m.screen = screenTab
	case key.Matches(msg, keyQuit):
		return m.requestQuit(armed)
	case key.Matches(msg, keyHelp):
		m.help.ShowAll = !m.help.ShowAll
	default:
		lines := len(m.reviewLines())
		m.reviewOffset = scrollReview(msg, m.reviewOffset, lines, reviewVisibleHeight(m.height-1, lines))
	}
	return m, nil
}

// updateHarness handles the Harnesses tab's own keys, then hands the rest to
// the hosted wizard and turns its outcome into tab behavior.
func (m *tabsModel) updateHarness(msg tea.KeyPressMsg, armed, atTop bool) (tea.Model, tea.Cmd) {
	w := m.harness
	if atTop {
		switch {
		case key.Matches(msg, keyReset):
			w.resetSelections()
			return m, nil
		}
	}

	w.status = ""
	w.handleKey(msg)
	m.status = w.status
	switch {
	case w.err != nil:
		m.err = w.err
		return m, tea.Quit
	case w.applied:
		w.applied = false
		m.apply(w.review)
		return m, nil
	case w.noChanges:
		w.noChanges = false
		m.status = statusNoChanges
		return m, nil
	case w.cancelled:
		w.cancelled = false
		return m.requestQuit(armed)
	}
	return m, nil
}

// apply runs a reviewed plan and shows its output.
func (m *tabsModel) apply(review Review) {
	var out bytes.Buffer
	err := review.Apply(&out, &out)
	text := strings.TrimRight(out.String(), "\n")
	if err != nil {
		if text != "" {
			text += "\n"
		}
		text += "error: " + err.Error()
		m.failed = true
	}
	m.outputs = append(m.outputs, text)
	m.result = text
	m.resultFailed = err != nil
	m.screen = screenResult
}

// reload refreshes every tab after an apply and drops pending changes. When
// the Catalog's source changed, it starts downloading the new one.
func (m *tabsModel) reload() tea.Cmd {
	var cmd tea.Cmd
	if m.flow.Settings != nil {
		m.settings = m.flow.Settings()
		m.flow.Catalog.Store = m.settings.Store
		if m.flow.Catalog.Fetch != nil && m.settings.Where != "" && m.settings.Where != m.flow.Catalog.Where {
			m.flow.Catalog.Where = m.settings.Where
			m.src, m.offline, m.listErr = nil, nil, nil
			m.loading = true
			cmd = m.fetch()
			if m.flow.Catalog.Entries != nil {
				m.entries, m.listErr = m.flow.Catalog.Entries(nil)
			}
		}
	}

	m.marks = make(map[string]mark)
	if m.flow.Catalog.Entries != nil && !m.loading && m.listErr == nil {
		entries, err := m.flow.Catalog.Entries(m.src)
		if err != nil {
			m.listErr = err
		} else {
			m.entries = entries
		}
	}
	if m.cursor >= len(m.entries) {
		m.cursor = 0
	}

	old := m.harness
	m.harness = m.newHarness()
	m.harness.matrixRow, m.harness.matrixCol = old.matrixRow, old.matrixCol
	m.harness.help.ShowAll = old.help.ShowAll
	return cmd
}

func (m *tabsModel) reviewLines() []string {
	_, inner := cardLayout(m.width)
	return strings.Split(newTheme(m.dark).plan.Width(inner).Render(m.review.Text), "\n")
}

func (m *tabsModel) View() tea.View {
	pad, inner := cardLayout(m.width)
	t := newTheme(m.dark)
	var (
		subtitle string
		sections []string
		keys     shortHelp
		hm       = m.help
	)
	switch {
	case m.screen == screenResult:
		subtitle = "Applied."
		if m.resultFailed {
			subtitle = "Apply failed."
		}
		sections = []string{t.plan.Width(inner).Render(m.result)}
		keys = resultKeys{}
	case m.screen == screenReview:
		subtitle = "Review and confirm."
		lines := m.reviewLines()
		sections = reviewWindow(t, lines, m.reviewOffset, reviewVisibleHeight(m.height-1, len(lines)))
		keys = reviewKeys{}
	case m.tab == TabCatalog:
		subtitle = "Download, update, or delete items in your store."
		sections = m.catalogSections(t, inner)
		keys = catalogKeys{}
		if m.usage {
			keys = usageKeys{}
		}
	case m.tab == TabSettings:
		subtitle = "Choose where your store lives and which repository the Catalog uses."
		sections = m.settingsSections(t, inner)
		keys = settingsKeys{}
		if m.editing {
			keys = editKeys{}
		}
		if m.picking {
			keys = pickKeys{}
		}
	default:
		if m.harness.step != stepReview {
			// The matrix's fixed count covers a one-line help and leaves out
			// the card's two margin lines; the tabs add the tab bar and the
			// blank line above it.
			m.harness.extraLines = 4 + helpLines(t, m.harness.help, harnessKeys{}, inner) - 1 + m.statusLines()
		}
		subtitle, sections = m.harness.content(t, inner)
		hm = m.harness.help
		keys = harnessKeys{}
		if m.harness.step == stepReview {
			keys = reviewKeys{}
		}
	}
	if m.status != "" {
		sections = append(sections, "", t.accent.Width(inner).Render(m.status))
	}
	card := t.tabCard(pad, inner, m.tabBar(t), subtitle, sections, wrappedHelp(t, hm, keys, inner))
	if m.usage && m.tab == TabCatalog && m.screen == screenTab && m.cursor < len(m.entries) {
		card = overlay(card, m.usagePopup(t, inner))
	}
	v := tea.NewView(card)
	v.AltScreen = true
	return v
}

// overlay draws popup centered over base.
func overlay(base, popup string) string {
	bw, bh := lipgloss.Width(base), lipgloss.Height(base)
	pw, ph := lipgloss.Width(popup), lipgloss.Height(popup)
	c := lipgloss.NewCanvas(max(bw, pw), max(bh, ph))
	c.Compose(lipgloss.NewCompositor(
		lipgloss.NewLayer(base),
		lipgloss.NewLayer(popup).X(max(0, (bw-pw)/2)).Y(max(0, (bh-ph)/2)).Z(1),
	))
	return c.Render()
}

// usagePopup renders the focused row's "how to use" note: its usage text,
// the skills it requires, and the selected skills that require it.
func (m *tabsModel) usagePopup(t theme, inner int) string {
	e := m.entries[m.cursor]
	width := min(64, inner-4)
	if width < 20 {
		width = 20
	}
	body := t.bold.Render(e.Name) + t.faint.Render("  "+e.Group)
	usage := e.Usage
	switch {
	case e.ID == store.SettingsID:
		usage = "Settings for Claude Code. Linking adds them to your ~/.claude/settings.json and leaves everything else in that file alone; unlinking removes only what was added."
	case isFile(e):
		usage = "Your global instructions. Every harness loads them through a link; edit them in the store or the source."
	case usage == "":
		usage = "No usage notes for this skill."
	}
	body += "\n\n" + lipgloss.NewStyle().Width(width).Render(usage)
	if len(e.Requires) > 0 {
		body += "\n\n" + lipgloss.NewStyle().Width(width).Render(t.faint.Render("Requires: ")+strings.Join(e.Requires, ", "))
	}
	if !isFile(e) {
		if by := m.requires().Dependents(m.allSkills(), e.Name); len(by) > 0 {
			body += "\n" + lipgloss.NewStyle().Width(width).Render(t.faint.Render("Required by: ")+strings.Join(by, ", "))
		}
	}
	body += "\n\n" + t.faint.Render("any key to close")
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(t.accent.GetForeground()).
		Padding(0, 1).
		Render(body)
}

// allSkills is the name of every skill row.
func (m *tabsModel) allSkills() map[string]bool {
	set := make(map[string]bool)
	for _, e := range m.entries {
		if !isFile(e) {
			set[e.Name] = true
		}
	}
	return set
}

// wrappedHelp renders the short help across as many lines as it needs, so
// no key is cut off. The full help ("?") renders a tab's titled groups, or
// the help model's columns for the other screens.
func wrappedHelp(t theme, model help.Model, keys shortHelp, inner int) string {
	if model.ShowAll {
		if g, ok := keys.(groupedKeys); ok {
			return groupedHelp(t, model.Styles, g.groups(), inner)
		}
		model.SetWidth(inner)
		return model.View(keys.(help.KeyMap))
	}
	styles := model.Styles
	sep := styles.ShortSeparator.Render(model.ShortSeparator)
	var lines []string
	line, width := "", 0
	for _, b := range keys.ShortHelp() {
		if !b.Enabled() {
			continue
		}
		item := styles.ShortKey.Render(b.Help().Key) + " " + styles.ShortDesc.Render(b.Help().Desc)
		w := cellWidth(b.Help().Key + " " + b.Help().Desc)
		switch {
		case width == 0:
			line, width = item, w
		case width+cellWidth(model.ShortSeparator)+w > inner:
			lines = append(lines, line)
			line, width = item, w
		default:
			line += sep + item
			width += cellWidth(model.ShortSeparator) + w
		}
	}
	return strings.Join(append(lines, line), "\n")
}

// helpExtra is how many more lines the shown help takes than the short help
// the tabs' fixed row counts assume, so the open full help never pushes the
// card past the bottom of the terminal.
func helpExtra(t theme, model help.Model, keys shortHelp, inner int) int {
	if !model.ShowAll {
		return 0
	}
	short := model
	short.ShowAll = false
	return max(0, helpLines(t, model, keys, inner)-helpLines(t, short, keys, inner))
}

// helpLines is how many lines the shown help takes.
func helpLines(t theme, model help.Model, keys shortHelp, inner int) int {
	return strings.Count(wrappedHelp(t, model, keys, inner), "\n") + 1
}

// statusLines is how many lines the status adds under a tab: a blank line
// and the status itself.
func (m *tabsModel) statusLines() int {
	if m.status == "" {
		return 0
	}
	return 2
}

// shortHelp is any help layout; groupedKeys is a tab's, whose full help
// renders as titled groups.
type (
	shortHelp   interface{ ShortHelp() []key.Binding }
	groupedKeys interface{ groups() []helpGroup }
)

// Full-help spacing: between a key and its action, and between groups.
const (
	helpKeyGap   = 2
	helpGroupGap = 4
)

// groupedHelp lays the groups out left to right as titled columns, starting
// a new row, after a blank line, when the next group would not fit inner.
func groupedHelp(t theme, styles help.Styles, groups []helpGroup, inner int) string {
	var rows [][]string
	var row []string
	width := 0
	for _, g := range groups {
		col := renderHelpGroup(t, styles, g)
		w := lipgloss.Width(col)
		if len(row) > 0 && width+helpGroupGap+w > inner {
			rows = append(rows, row)
			row, width = nil, 0
		}
		if len(row) > 0 {
			width += helpGroupGap
		}
		row = append(row, col)
		width += w
	}
	rows = append(rows, row)

	parts := make([]string, len(rows))
	for i, cols := range rows {
		gap := strings.Repeat(" ", helpGroupGap)
		joined := make([]string, 0, 2*len(cols))
		for j, col := range cols {
			if j > 0 {
				joined = append(joined, gap)
			}
			joined = append(joined, col)
		}
		parts[i] = lipgloss.JoinHorizontal(lipgloss.Top, joined...)
	}
	return strings.Join(parts, "\n\n")
}

// renderHelpGroup renders one group: its title, then each key padded to the
// group's widest key and followed by its action.
func renderHelpGroup(t theme, styles help.Styles, g helpGroup) string {
	keyWidth := 0
	for _, b := range g.keys {
		keyWidth = max(keyWidth, cellWidth(b.Help().Key))
	}
	lines := []string{t.accent.Bold(true).Render(g.title)}
	for _, b := range g.keys {
		k := padRight(styles.FullKey.Render(b.Help().Key), keyWidth+helpKeyGap)
		lines = append(lines, k+styles.FullDesc.Render(b.Help().Desc))
	}
	return strings.Join(lines, "\n")
}

// tabBar renders the tab names with the active one bracketed.
func (m *tabsModel) tabBar(t theme) string {
	parts := make([]string, len(tabNames))
	for i, name := range tabNames {
		if Tab(i) == m.tab {
			parts[i] = t.accent.Bold(true).Render("[" + name + "]")
		} else {
			parts[i] = t.faint.Render(name)
		}
	}
	return strings.Join(parts, "  ")
}

// catalogSections renders the Catalog tab: the source line, the grouped
// rows, the focused row's details, and the pending counts.
func (m *tabsModel) catalogSections(t theme, inner int) []string {
	var sections []string
	switch {
	case m.loading:
		sections = append(sections, t.faint.Render("Loading the catalog from "+m.flow.Catalog.Where+"…"))
	case m.src != nil:
		sections = append(sections, "Source: "+m.src.Label)
	default:
		sections = append(sections, "Source: "+m.flow.Catalog.Where)
	}
	if m.offline != nil {
		sections = append(sections, t.danger.Width(inner).Render(fmt.Sprintf("offline: %v; showing installed items only", m.offline)))
	}
	if m.listErr != nil {
		sections = append(sections, t.danger.Width(inner).Render("error: "+m.listErr.Error()))
	}

	if len(m.entries) == 0 {
		where := m.flow.Catalog.Store
		if m.src != nil {
			where = m.src.Label
		}
		return append(sections, "", fmt.Sprintf("No items in %s.", where))
	}

	lines, cursorLine, itemLine := m.catalogLines(t, inner)
	fixed := 20 + len(sections) - 1 + helpExtra(t, m.help, catalogKeys{}, inner) + m.statusLines()
	visible := m.height - fixed
	if m.height <= 0 {
		visible = 24 - fixed
	}
	scrolls := len(lines) > visible
	if scrolls {
		visible -= 2
	}
	if visible < 1 {
		visible = 1
	}
	top := 0
	if cursorLine >= visible {
		top = cursorLine - visible + 1
	}
	end := top + visible
	if end > len(lines) {
		end = len(lines)
	}
	sections = append(sections, lines[top:end]...)
	if scrolls {
		first, last := -1, -1
		for i := top; i < end; i++ {
			if itemLine[i] >= 0 {
				if first < 0 {
					first = itemLine[i]
				}
				last = itemLine[i]
			}
		}
		sections = append(sections, "", t.faint.Render(fmt.Sprintf("items %d-%d of %d", first+1, last+1, len(m.entries))))
	}

	sections = append(sections, "", t.faint.Render(truncateCell(m.catalogDetails(), inner)), m.catalogCounts())
	return sections
}

// catalogLines renders the group headers and rows. cursorLine is the
// focused row's line; itemLine maps each line to its entry index, or -1 for
// a header.
func (m *tabsModel) catalogLines(t theme, inner int) (lines []string, cursorLine int, itemLine []int) {
	nameWidth := 0
	for _, e := range m.entries {
		if w := cellWidth(m.rowName(e)); w > nameWidth {
			nameWidth = w
		}
	}
	if max := inner - 6 - 24; nameWidth > max {
		nameWidth = max
	}
	if nameWidth < 8 {
		nameWidth = 8
	}

	group := ""
	for i, e := range m.entries {
		if i == 0 || e.Group != group {
			group = e.Group
			lines = append(lines, t.faint.Render("── "+group+" ──"))
			itemLine = append(itemLine, -1)
		}
		var tags []string
		if e.Update {
			tags = append(tags, "↑ update")
		}
		if e.LocalEdits {
			tags = append(tags, "(local edits)")
		}
		row := m.markText(e) + " " + padRight(truncateCell(m.rowName(e), nameWidth), nameWidth)
		if len(tags) > 0 {
			row += "  " + strings.Join(tags, "  ")
		}
		switch {
		case i == m.cursor:
			cursorLine = len(lines)
			row = t.bar.Render(padRight(truncateCell("❯ "+row, inner), inner))
		case e.Unavailable != "":
			row = t.faint.Render("  " + row)
		default:
			row = "  " + row
		}
		lines = append(lines, row)
		itemLine = append(itemLine, i)
	}
	return lines, cursorLine, itemLine
}

func (m *tabsModel) rowName(e CatalogEntry) string {
	if e.Unavailable != "" {
		return e.Name + " (unavailable)"
	}
	return e.Name
}

func (m *tabsModel) markText(e CatalogEntry) string {
	switch m.marks[e.ID] {
	case markInstall:
		return "[+]"
	case markUpdate:
		return "[↑]"
	case markDelete:
		return "[-]"
	}
	if e.Installed {
		return "[x]"
	}
	return "[ ]"
}

// catalogDetails explains the focused row when it needs explaining.
func (m *tabsModel) catalogDetails() string {
	if m.cursor >= len(m.entries) {
		return ""
	}
	e := m.entries[m.cursor]
	switch {
	case e.Unavailable != "":
		return e.Unavailable
	case e.NotInSource:
		return "Installed, but the source no longer offers it."
	case e.Unmanaged:
		return "Present in the store but not managed (download adopts it if identical)."
	case len(e.Requires) > 0:
		return "Requires " + strings.Join(e.Requires, ", ") + "."
	}
	return ""
}

// catalogCounts summarizes the pending marks.
func (m *tabsModel) catalogCounts() string {
	counts := map[mark]int{}
	for _, mk := range m.marks {
		counts[mk]++
	}
	var parts []string
	for _, c := range []struct {
		mark mark
		verb string
	}{{markInstall, "to download"}, {markUpdate, "to update"}, {markDelete, "to delete"}} {
		if counts[c.mark] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", counts[c.mark], c.verb))
		}
	}
	if len(parts) == 0 {
		return "No pending changes"
	}
	return strings.Join(parts, ", ")
}
