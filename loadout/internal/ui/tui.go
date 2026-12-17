package ui

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
)

// The Bubble Tea models behind the interactive paths. Each model is a plain
// value run by the caller with tea.NewProgram; the caller prints the final
// "Cancelled." / "Confirmation received" messages itself, after the program
// has restored the terminal and left the alternate screen.
//
// Terminal restoration is Bubble Tea's job: the pinned v2.1.0 renderer exits
// the alternate screen and re-enables the cursor in its shutdown path, which
// runs on normal exits, on the esc/ctrl+c handled by these models, on
// SIGINT/SIGTERM, and after a recovered panic.

// runProgram runs one model on the process terminal. The models handle
// ctrl+c and esc themselves, so a SIGINT-interrupted program is a
// cancellation, not a failure.
//
// input, when non-nil, is handed to Bubble Tea as its input reader. The
// caller owns and closes it: one CLI invocation can run setup, the wizard,
// and a confirmation on the same file, and Bubble Tea restores raw mode after
// each program.
func runProgram(model tea.Model, input io.Reader) error {
	options := make([]tea.ProgramOption, 0, 1)
	if input != nil {
		options = append(options, tea.WithInput(input))
	}
	if _, err := tea.NewProgram(model, options...).Run(); err != nil && !errors.Is(err, tea.ErrInterrupted) {
		return err
	}
	return nil
}

// Key bindings shared by the interactive screens. Match bindings stay
// separate from the help bindings so one binding can never match two
// directions; the help model only renders the help side.
var (
	keyUpward    = key.NewBinding(key.WithKeys("up", "k"))
	keyDownward  = key.NewBinding(key.WithKeys("down", "j"))
	keyLeftward  = key.NewBinding(key.WithKeys("left", "h"))
	keyRightward = key.NewBinding(key.WithKeys("right", "l"))
	keyMove      = key.NewBinding(key.WithKeys("up", "down", "k", "j"), key.WithHelp("↑/↓", "move"))
	keyMoveCells = key.NewBinding(key.WithKeys("left", "right", "h", "l"), key.WithHelp("←/→", "harness"))
	keyToggle    = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "toggle"))
	keyAll       = key.NewBinding(key.WithKeys("a", "A"), key.WithHelp("a", "select all"))
	keyNone      = key.NewBinding(key.WithKeys("n", "N"), key.WithHelp("n", "select none"))
	keyRow       = key.NewBinding(key.WithKeys("s"))
	keyColumn    = key.NewBinding(key.WithKeys("c"))
	keyReview    = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "review"))
	keyApply     = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "apply"))
	keyBack      = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back"))
	keyCancel    = key.NewBinding(key.WithKeys("esc", "ctrl+c"), key.WithHelp("esc", "cancel"))
	keyQuit      = key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "cancel"))
	keyHelp      = key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "all keys"))
	keyPageUp    = key.NewBinding(key.WithKeys("pgup"), key.WithHelp("pgup/pgdown", "scroll"))
	keyPageDown  = key.NewBinding(key.WithKeys("pgdown"))
)

// reviewKeys is the review step's help layout: one keypress applies.
type reviewKeys struct{}

func (reviewKeys) ShortHelp() []key.Binding {
	return []key.Binding{keyApply, keyPageUp, keyBack, keyQuit, keyHelp}
}

func (reviewKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{keyApply},
		{keyPageUp, keyBack, keyQuit, keyHelp},
	}
}

// confirmKeys is the standalone review program's help layout: with no select
// step to return to, esc cancels the whole run.
type confirmKeys struct{}

func (confirmKeys) ShortHelp() []key.Binding {
	return []key.Binding{keyApply, keyPageUp, keyCancel, keyHelp}
}

func (confirmKeys) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{keyApply},
		{keyPageUp, keyCancel, keyHelp},
	}
}

// Review is a planned change shown on a review step. The caller builds Text
// from the same plan its Apply closure executes, so exactly what was shown is
// applied. Apply writes its progress to stdout and stderr.
type Review struct {
	Text  string
	Apply func(stdout, stderr io.Writer) error
}

// WizardFlow configures the Harnesses tab: one matrix with an instructions
// row and a row per installed skill, and a column per harness.
type WizardFlow struct {
	Ctx harness.Context

	// InstructionsMissing adds a hint to download AGENTS.global.md in the
	// Catalog tab; the matrix then has no instructions row.
	InstructionsMissing bool

	// Error replaces the matrix when the tab cannot be prepared.
	Error error

	// Matrix is the prepared matrix. It is nil or empty when nothing is
	// installed.
	Matrix *SkillsMatrix

	// Review turns a matrix selection into a review. ok is false when the
	// selection leads to no changes at all.
	Review func(selection map[string]bool) (review Review, ok bool, err error)
}

// wizardStep identifies the Harnesses tab's current screen.
type wizardStep int

const (
	stepMatrix wizardStep = iota
	stepReview
	stepError
)

// wizard drives the Harnesses tab: the matrix, a preparation error, and the
// plan review. The tabs model hosts it and turns its outcome flags into tab
// behavior.
type wizard struct {
	flow WizardFlow
	step wizardStep
	help help.Model
	dark bool

	width  int
	height int

	// extraLines is how many lines a host (the tab bar) adds around the
	// card, so the matrix still fits the terminal.
	extraLines int

	matrixRow      int
	matrixCol      int
	matrixSelected map[string]bool

	review       Review
	reviewOffset int

	// reviewLinesCache is keyed by the review text, card width, and theme;
	// scrolling would otherwise re-wrap the whole plan on every keypress.
	reviewLinesCache []string
	reviewLinesText  string
	reviewLinesWidth int
	reviewLinesDark  bool
	reviewLinesValid bool

	applied   bool
	cancelled bool
	noChanges bool
	err       error
	status    string // explains what required skills changed; the tabs show it
}

func newWizard(flow WizardFlow) *wizard {
	m := &wizard{
		flow:   flow,
		help:   help.New(),
		dark:   true,
		width:  80,
		height: 24,
	}
	m.resetSelections()
	m.showMatrix()
	applyHelpStyles(&m.help, m.dark)
	return m
}

// resetSelections drops every pending change: the selection goes back to
// the current links.
func (m *wizard) resetSelections() {
	m.matrixSelected = make(map[string]bool)
	if m.flow.Matrix != nil {
		for key, on := range m.flow.Matrix.Initial {
			if on {
				m.matrixSelected[key] = true
			}
		}
	}
}

// showMatrix shows the matrix, or the preparation error.
func (m *wizard) showMatrix() {
	m.step = stepMatrix
	if m.flow.Error != nil {
		m.step = stepError
	}
}

// pending reports whether the selection differs from the current links.
func (m *wizard) pending() bool {
	if m.flow.Matrix == nil {
		return false
	}
	if !sameSelection(m.matrixSelected, m.flow.Matrix.Initial) {
		return true
	}
	// A kept stale cell is a pending sync.
	for key, cell := range m.flow.Matrix.Cells {
		if m.matrixSelected[key] && cell.State == harness.Managed && cell.Stale {
			return true
		}
	}
	return false
}

func sameSelection(selected, initial map[string]bool) bool {
	count := 0
	for key, on := range initial {
		if on {
			count++
			if !selected[key] {
				return false
			}
		}
	}
	return count == len(selected)
}

// MatrixSelection returns a copy of the current selection.
func (m *wizard) MatrixSelection() map[string]bool {
	selection := make(map[string]bool, len(m.matrixSelected))
	for key, on := range m.matrixSelected {
		if on {
			selection[key] = true
		}
	}
	return selection
}

func (m *wizard) setDark(dark bool) {
	m.dark = dark
	applyHelpStyles(&m.help, dark)
}

func (m *wizard) setSize(width, height int) {
	if width > 0 {
		m.width = width
	}
	if height > 0 {
		m.height = height
	}
}

func (m *wizard) handleKey(msg tea.KeyPressMsg) {
	switch m.step {
	case stepMatrix:
		m.updateMatrix(msg)
	case stepError:
		m.updateError(msg)
	default:
		m.updateReview(msg)
	}
}

// cancel asks the host to quit without changes.
func (m *wizard) cancel() {
	m.cancelled = true
}

// Hints shown on the recoverable screens.
const (
	noHarnessHint        = "No supported harnesses were detected. Use --all to show every supported target."
	instructionsMissHint = "AGENTS.global.md is not in the store. Download it in the Catalog tab."
	nothingInstalledHint = "Nothing installed in %s. Download items in the Catalog tab."
)

// updateMatrix drives the item-by-harness matrix.
func (m *wizard) updateMatrix(msg tea.KeyPressMsg) {
	matrix := m.flow.Matrix
	if matrix == nil || len(matrix.Skills) == 0 || len(matrix.Harnesses) == 0 {
		// Nothing to move over or toggle. Keep the screen recoverable and
		// never compute a cursor modulo zero.
		switch {
		case key.Matches(msg, keyReview):
			m.reviewMatrix()
		case key.Matches(msg, keyQuit), key.Matches(msg, keyBack):
			m.cancel()
		case key.Matches(msg, keyHelp):
			m.help.ShowAll = !m.help.ShowAll
		}
		return
	}
	if m.matrixRow >= len(matrix.Skills) {
		m.matrixRow = len(matrix.Skills) - 1
	}
	if m.matrixCol >= len(matrix.Harnesses) {
		m.matrixCol = len(matrix.Harnesses) - 1
	}

	switch {
	case key.Matches(msg, keyUpward):
		m.matrixRow = (m.matrixRow + len(matrix.Skills) - 1) % len(matrix.Skills)
	case key.Matches(msg, keyDownward):
		m.matrixRow = (m.matrixRow + 1) % len(matrix.Skills)
	case key.Matches(msg, keyLeftward):
		m.matrixCol = (m.matrixCol + len(matrix.Harnesses) - 1) % len(matrix.Harnesses)
	case key.Matches(msg, keyRightward):
		m.matrixCol = (m.matrixCol + 1) % len(matrix.Harnesses)
	case key.Matches(msg, keyToggle):
		m.toggleMatrixCell()
	case key.Matches(msg, keyAll):
		var cells []MatrixCell
		for _, row := range matrix.Skills {
			for _, h := range matrix.Harnesses {
				if cell, ok := matrix.Cell(row, h.ID); ok {
					cells = append(cells, cell)
				}
			}
		}
		m.setMatrixCells(cells, true)
	case key.Matches(msg, keyNone):
		m.matrixSelected = make(map[string]bool)
	case key.Matches(msg, keyRow):
		var cells []MatrixCell
		for _, h := range matrix.Harnesses {
			if cell, ok := matrix.Cell(matrix.Skills[m.matrixRow], h.ID); ok {
				cells = append(cells, cell)
			}
		}
		m.toggleMatrixCells(cells)
	case key.Matches(msg, keyColumn):
		var cells []MatrixCell
		for _, row := range matrix.Skills {
			if cell, ok := matrix.Cell(row, matrix.Harnesses[m.matrixCol].ID); ok {
				cells = append(cells, cell)
			}
		}
		m.toggleMatrixCells(cells)
	case key.Matches(msg, keyReview):
		m.reviewMatrix()
	case key.Matches(msg, keyQuit), key.Matches(msg, keyBack):
		m.cancel()
	case key.Matches(msg, keyHelp):
		m.help.ShowAll = !m.help.ShowAll
	}
}

func (m *wizard) toggleMatrixCell() {
	matrix := m.flow.Matrix
	if matrix == nil || m.matrixRow < 0 || m.matrixRow >= len(matrix.Skills) ||
		m.matrixCol < 0 || m.matrixCol >= len(matrix.Harnesses) {
		return
	}
	cell, ok := matrix.Cell(matrix.Skills[m.matrixRow], matrix.Harnesses[m.matrixCol].ID)
	if !ok || !cell.Selectable() {
		return
	}
	m.setMatrixCells([]MatrixCell{cell}, !m.matrixSelected[cell.Key()])
}

// toggleMatrixCells selects every selectable cell, or clears them all when
// they are all selected already.
func (m *wizard) toggleMatrixCells(cells []MatrixCell) {
	all := true
	for _, cell := range cells {
		if cell.Selectable() && !m.matrixSelected[cell.Key()] {
			all = false
		}
	}
	m.setMatrixCells(cells, !all)
}

// setMatrixCells selects (on) or clears the selectable cells, harness by
// harness. Selecting a skill also selects the skills it requires in that
// harness, or refuses when one of them cannot be linked there; clearing a
// skill keeps it while another selected skill in that harness requires it.
func (m *wizard) setMatrixCells(cells []MatrixCell, on bool) {
	matrix := m.flow.Matrix
	names := make(map[string][]string) // harness ID -> skill names
	for _, cell := range cells {
		switch {
		case !cell.Selectable():
		case cell.Skill == InstructionsRow && on:
			m.matrixSelected[cell.Key()] = true
		case cell.Skill == InstructionsRow:
			delete(m.matrixSelected, cell.Key())
		default:
			names[cell.HarnessID] = append(names[cell.HarnessID], cell.Skill)
		}
	}
	added := make(map[string]string)
	kept := make(map[string]string)
	chosen := make(map[string]bool)
	var blocked []skill.Need
	for _, h := range matrix.Harnesses {
		if len(names[h.ID]) == 0 {
			continue
		}
		set := make(map[string]bool)
		for _, name := range matrix.Skills {
			if name != InstructionsRow && m.matrixSelected[skill.CellKey(name, h.ID)] {
				set[name] = true
			}
		}
		can := func(name string) bool {
			cell, ok := matrix.Cell(name, h.ID)
			return ok && cell.Selectable()
		}
		if on {
			for _, name := range names[h.ID] {
				if set[name] {
					continue
				}
				next, more, refused := matrix.Requires.Enable(set, []string{name}, can)
				if len(refused) > 0 {
					blocked = append(blocked, refused...)
					continue
				}
				set = next
				chosen[name] = true
				for req, by := range more {
					added[req] = by
				}
			}
		} else {
			next, more := matrix.Requires.Disable(set, names[h.ID])
			if len(cells) == 1 && len(more) > 0 {
				name := names[h.ID][0]
				by := matrix.Requires.Dependents(next, name)
				m.status = fmt.Sprintf("%s is required by %s in %s; deselect %s first.", name, joinNames(by), h.Name, pronoun(by))
				return
			}
			set = next
			for req, by := range more {
				kept[req] = by
			}
		}
		for _, name := range matrix.Skills {
			if name == InstructionsRow {
				continue
			}
			key := skill.CellKey(name, h.ID)
			if set[name] {
				m.matrixSelected[key] = true
			} else {
				delete(m.matrixSelected, key)
			}
		}
	}
	for name := range chosen {
		delete(added, name)
	}
	m.status = dependencyStatus(added, kept, blocked)
}

// reviewMatrix asks the caller to build the review for the current
// selection; no changes at all is reported instead.
func (m *wizard) reviewMatrix() {
	if m.flow.Review == nil {
		m.noChanges = true
		return
	}
	m.startReview(m.flow.Review(m.MatrixSelection()))
}

func (m *wizard) startReview(review Review, ok bool, err error) {
	if err != nil {
		m.err = err
		return
	}
	if !ok {
		m.noChanges = true
		return
	}
	m.review = review
	m.reviewOffset = 0
	m.step = stepReview
}

func (m *wizard) updateReview(msg tea.KeyPressMsg) {
	switch {
	case key.Matches(msg, keyApply):
		m.applied = true
	case key.Matches(msg, keyBack):
		m.showMatrix()
	case key.Matches(msg, keyQuit):
		m.cancel()
	case key.Matches(msg, keyHelp):
		m.help.ShowAll = !m.help.ShowAll
	default:
		lines := len(m.reviewLines())
		m.reviewOffset = scrollReview(msg, m.reviewOffset, lines, reviewVisibleHeight(m.height-m.extraLines, lines))
	}
}

// updateError shows the preparation error.
func (m *wizard) updateError(msg tea.KeyPressMsg) {
	switch {
	case key.Matches(msg, keyQuit), key.Matches(msg, keyBack):
		m.cancel()
	case key.Matches(msg, keyHelp):
		m.help.ShowAll = !m.help.ShowAll
	}
}

// reviewVisibleHeight is how many lines of a total-line plan a review shows in
// a terminal of the given height (24 rows when unknown). A plan that scrolls
// gives up two more rows to the position indicator.
func reviewVisibleHeight(height, total int) int {
	if height <= 0 {
		height = 24
	}
	visible := height - 13
	if total > visible {
		visible -= 2
	}
	if visible < 1 {
		visible = 1
	}
	return visible
}

// scrollReview returns the review offset after a scroll key, clamped so the
// last page of a total-line plan stays full. Other keys leave it unchanged.
func scrollReview(msg tea.KeyPressMsg, offset, total, visible int) int {
	switch {
	case key.Matches(msg, keyUpward):
		offset--
	case key.Matches(msg, keyDownward):
		offset++
	case key.Matches(msg, keyPageUp):
		offset -= visible / 2
	case key.Matches(msg, keyPageDown):
		offset += visible / 2
	}
	return clampReviewOffset(offset, total, visible)
}

func clampReviewOffset(offset, total, visible int) int {
	if max := total - visible; offset > max {
		offset = max
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

// reviewWindow renders the visible slice of a plan's lines, a position
// indicator when it scrolls, and the apply prompt.
func reviewWindow(t theme, lines []string, offset, visible int) []string {
	offset = clampReviewOffset(offset, len(lines), visible)
	end := offset + visible
	if end > len(lines) {
		end = len(lines)
	}
	sections := make([]string, 0, visible+4)
	sections = append(sections, lines[offset:end]...)
	if len(lines) > visible {
		sections = append(sections, "", t.faint.Render(fmt.Sprintf("lines %d-%d of %d", offset+1, end, len(lines))))
	}
	sections = append(sections, "", t.accent.Render("❯")+" "+t.bold.Render("Apply this plan?"))
	return sections
}

func (m *wizard) reviewLines() []string {
	if m.reviewLinesValid &&
		m.reviewLinesText == m.review.Text &&
		m.reviewLinesWidth == m.width &&
		m.reviewLinesDark == m.dark {
		return m.reviewLinesCache
	}
	_, inner := cardLayout(m.width)
	t := newTheme(m.dark)
	lines := strings.Split(t.plan.Width(inner).Render(m.review.Text), "\n")
	m.reviewLinesCache = lines
	m.reviewLinesText = m.review.Text
	m.reviewLinesWidth = m.width
	m.reviewLinesDark = m.dark
	m.reviewLinesValid = true
	return lines
}

// reviewSections renders the scrollable plan body and the apply prompt.
func (m *wizard) reviewSections(t theme, inner int) []string {
	lines := m.reviewLines()
	return reviewWindow(t, lines, m.reviewOffset, reviewVisibleHeight(m.height-m.extraLines, len(lines)))
}

// content renders the current screen's subtitle and sections. The host
// draws the help line.
func (m *wizard) content(t theme, inner int) (subtitle string, sections []string) {
	switch m.step {
	case stepMatrix:
		subtitle = "Link your instructions and skills into each harness."
		matrix := m.flow.Matrix
		if matrix == nil || len(matrix.Skills) == 0 {
			hint := fmt.Sprintf(nothingInstalledHint, harness.DisplayPath(m.flow.Ctx.Store, m.flow.Ctx.Home))
			return subtitle, []string{t.faint.Width(inner).Render(hint)}
		}
		if m.flow.InstructionsMissing {
			sections = append(sections, t.faint.Width(inner).Render(instructionsMissHint), "")
		}
		sections = append(sections,
			m.renderSkillsMatrix(t, inner),
			"",
			t.faint.Render(truncateCell(m.matrixDetails(), inner)),
			m.matrixStatus(),
		)
		if len(matrix.Harnesses) == 0 {
			sections = append(sections, "", t.faint.Width(inner).Render(noHarnessHint))
		}
	case stepError:
		subtitle = "Cannot prepare this view."
		sections = []string{t.danger.Width(inner).Render("error: " + m.flow.Error.Error())}
	default:
		subtitle = "Review and confirm."
		sections = m.reviewSections(t, inner)
	}
	return subtitle, sections
}

// ConfirmModel is the standalone review program used by link and unlink: it
// shows the plan, scrolling it when it is taller than the terminal, and applies
// it on a single keypress.
type ConfirmModel struct {
	plan   string
	help   help.Model
	dark   bool
	width  int
	height int
	offset int

	// Confirmed reports that the user pressed enter; esc and ctrl+c cancel.
	Confirmed bool
	Cancelled bool
}

// NewConfirmModel builds the confirmation prompt for a plan.
func NewConfirmModel(planText string) *ConfirmModel {
	m := &ConfirmModel{plan: planText, help: help.New(), dark: true, width: 80}
	applyHelpStyles(&m.help, m.dark)
	return m
}

func (m *ConfirmModel) Init() tea.Cmd { return tea.RequestBackgroundColor }

func (m *ConfirmModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		m.dark = msg.IsDark()
		applyHelpStyles(&m.help, m.dark)
		return m, nil
	case tea.WindowSizeMsg:
		if msg.Width > 0 {
			m.width = msg.Width
		}
		if msg.Height > 0 {
			m.height = msg.Height
		}
		return m, nil
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keyApply):
			m.Confirmed = true
			return m, tea.Quit
		case key.Matches(msg, keyBack), key.Matches(msg, keyQuit):
			m.Cancelled = true
			return m, tea.Quit
		case key.Matches(msg, keyHelp):
			m.help.ShowAll = !m.help.ShowAll
		default:
			lines := len(m.planLines())
			m.offset = scrollReview(msg, m.offset, lines, reviewVisibleHeight(m.height, lines))
		}
		return m, nil
	}
	return m, nil
}

func (m *ConfirmModel) planLines() []string {
	_, inner := cardLayout(m.width)
	return strings.Split(newTheme(m.dark).plan.Width(inner).Render(m.plan), "\n")
}

func (m *ConfirmModel) View() tea.View {
	pad, inner := cardLayout(m.width)
	t := newTheme(m.dark)
	lines := m.planLines()
	sections := reviewWindow(t, lines, m.offset, reviewVisibleHeight(m.height, len(lines)))
	v := tea.NewView(t.card(pad, inner, "Review and confirm.", sections, t.helpLine(m.help, confirmKeys{}, inner)))
	v.AltScreen = true
	return v
}
