package ui

// CatalogRow is one row of the read-only catalog table. Marks are true or
// false; UpdateText overrides the Update cell (for example "not in source").
type CatalogRow struct {
	Item       string
	Group      string
	Installed  bool
	Update     bool
	UpdateText string
	LocalEdits bool
}

// RenderCatalogTable renders the catalog table under title, followed by any
// notes, without a trailing newline. Callers print a message instead of an
// empty table.
func RenderCatalogTable(title string, rows []CatalogRow, notes []string) string {
	headers := []string{"Item", "Group", "Installed", "Update", "Local edits"}
	mark := func(on bool) string {
		if on {
			return "✓"
		}
		return ""
	}
	cells := make([][]string, 0, len(rows))
	for _, row := range rows {
		update := mark(row.Update)
		if row.UpdateText != "" {
			update = row.UpdateText
		}
		cells = append(cells, []string{row.Item, row.Group, mark(row.Installed), update, mark(row.LocalEdits)})
	}

	var extra []string
	if len(notes) > 0 {
		extra = append(extra, "", "Notes:")
		for _, note := range notes {
			extra = append(extra, "  "+note)
		}
	}
	return renderBorderedTable(title, headers, cells, extra)
}
