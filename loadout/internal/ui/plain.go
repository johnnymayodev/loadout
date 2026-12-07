// Package ui renders the interactive and plain-text user interface: the
// tabbed program, the plain-text tables and prompts, and the confirmation
// prompts.
package ui

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
)

// Prompter runs the interactions: the Bubble Tea models in tui.go when stdin
// and stdout are both terminals, and otherwise the plain-text path: line
// prompts over stdin and stdout, errors over stderr.
type Prompter struct {
	In          *bufio.Reader
	Out         io.Writer
	Err         io.Writer
	Interactive bool

	// TTY, when non-nil, is the controlling terminal handed to Bubble Tea as
	// its input. The CLI owns and closes it; the Prompter only reads from it.
	TTY io.Reader
}

// Ask writes the prompt and reads one line. ok is false when stdin is closed
// before any input; a final line without a trailing newline still counts, as
// in the TypeScript readline implementation.
func (p Prompter) Ask(message string) (answer string, ok bool) {
	fmt.Fprint(p.Out, message)
	line, err := p.In.ReadString('\n')
	if err != nil && line == "" {
		return "", false
	}
	return strings.TrimRight(line, "\r\n"), true
}

// Confirm asks for approval after showing the plan text. With a terminal the
// review screen applies on a single enter and cancels on esc; without one it
// prompts for an explicit "yes". needsTerminal, when set, becomes an error
// instead of a prompt when the session has no terminal. It returns false when
// the user cancelled.
func (p Prompter) Confirm(planText, prompt, confirmation, needsTerminal string) (bool, error) {
	if p.Interactive {
		model := NewConfirmModel(planText)
		if err := runProgram(model, p.TTY); err != nil {
			return false, err
		}
		if model.Confirmed {
			fmt.Fprintln(p.Out, confirmation)
			return true, nil
		}
		fmt.Fprintln(p.Out, "Cancelled. No changes made.")
		return false, nil
	}

	fmt.Fprintln(p.Out, planText)
	if needsTerminal != "" {
		return false, errors.New(needsTerminal)
	}
	answer, ok := p.Ask(prompt)
	if !ok {
		fmt.Fprintln(p.Out, "Cancelled (no confirmation received). No changes made.")
		return false, nil
	}
	if strings.ToLower(strings.TrimSpace(answer)) == "yes" {
		fmt.Fprintln(p.Out, confirmation)
		return true, nil
	}
	fmt.Fprintln(p.Out, "Cancelled. No changes made.")
	return false, nil
}

// RenderTable renders the harness table without a trailing newline. A
// focusedIndex of -1 means no focused row.
func RenderTable(harnesses []harness.Harness, ctx harness.Context, selected map[string]bool, focusedIndex int) (string, error) {
	headers := []string{"", "Harness", "Installed", "Global instructions"}
	rows := make([][]string, 0, len(harnesses))
	for i, h := range harnesses {
		focused := ""
		if i == focusedIndex {
			focused = ">"
		}
		check := " "
		if selected[h.ID] {
			check = "x"
		}
		installed, err := harness.IsInstalled(h, ctx)
		if err != nil {
			return "", err
		}
		installedCell := "No"
		if installed {
			installedCell = "Yes"
		}
		rows = append(rows, []string{
			focused,
			fmt.Sprintf("[%s] %s", check, h.Name),
			installedCell,
			harness.DisplayPath(h.Target, ctx.Home),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{"", "(none detected)", "", ""})
	}
	return renderBorderedTable("Global instructions: "+ctx.SourceFile, headers, rows, nil), nil
}

// renderBorderedTable renders a title, a blank line, the headers and rows
// inside a bordered table, and then any extra lines (a legend or notes). It
// returns the result without a trailing newline. Callers build the title,
// extras, and any placeholder row.
func renderBorderedTable(title string, headers []string, rows [][]string, extra []string) string {
	widths := make([]int, len(headers))
	for i, header := range headers {
		widths[i] = cellWidth(header)
	}
	for _, row := range rows {
		for i, cell := range row {
			if width := cellWidth(cell); width > widths[i] {
				widths[i] = width
			}
		}
	}

	border := func(left, middle, right string) string {
		segments := make([]string, len(widths))
		for i, width := range widths {
			segments[i] = strings.Repeat("─", width+2)
		}
		return left + strings.Join(segments, middle) + right
	}
	renderRow := func(cells []string) string {
		padded := make([]string, len(cells))
		for i, cell := range cells {
			padded[i] = cell + strings.Repeat(" ", widths[i]-cellWidth(cell))
		}
		return "│ " + strings.Join(padded, " │ ") + " │"
	}

	lines := []string{
		title,
		"",
		border("┌", "┬", "┐"),
		renderRow(headers),
		border("├", "┼", "┤"),
	}
	for _, row := range rows {
		lines = append(lines, renderRow(row))
	}
	lines = append(lines, border("└", "┴", "┘"))
	lines = append(lines, extra...)
	return strings.Join(lines, "\n")
}

// cellWidth is the number of terminal columns a cell occupies. Lipgloss
// ignores ANSI sequences and measures wide characters (CJK, emoji) as two
// columns.
func cellWidth(cell string) int {
	return lipgloss.Width(cell)
}
