package plan

import (
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
)

// RenderStorePlan renders a store plan for review, without a trailing
// newline. Apply executes exactly the changes listed here.
func RenderStorePlan(p StorePlan, ctx harness.Context) string {
	lines := []string{"Store plan: " + harness.DisplayPath(p.Store, ctx.Home)}
	if p.Source != "" && len(p.Install)+len(p.Adopt)+len(p.Update) > 0 {
		lines = append(lines, "  Source: "+p.Source)
	}
	display := func(path string) string { return harness.DisplayPath(path, ctx.Home) }

	if len(p.Install) > 0 {
		lines = append(lines, "  Download:")
		for _, c := range p.Install {
			lines = append(lines, "    "+c.ID)
		}
	}
	if len(p.Adopt) > 0 {
		lines = append(lines, "  Record identical existing copies as managed (no copy):")
		for _, c := range p.Adopt {
			lines = append(lines, "    "+c.ID+" at "+display(c.Path))
		}
	}
	if len(p.Update) > 0 {
		lines = append(lines, "  Update:")
		for _, c := range p.Update {
			lines = append(lines, "    "+c.ID)
			for _, copy := range c.Copies {
				lines = append(lines, "      re-copy into "+display(copy.Target))
			}
			lines = appendItemSettings(lines, c, ctx)
		}
	}
	if len(p.Delete) > 0 {
		lines = append(lines, "  Delete from the store, after removing their managed links in every harness:")
		for _, c := range p.Delete {
			lines = append(lines, "    "+c.ID)
			for _, link := range c.Links {
				kind := "symlink"
				if link.Copy {
					kind = "copy"
				}
				lines = append(lines, "      remove managed "+kind+" "+display(link.Target))
			}
			for _, target := range c.Untouched {
				lines = append(lines, "      leave untouched (not a managed symlink): "+display(target))
			}
			lines = appendItemSettings(lines, c, ctx)
		}
	}

	var edited []string
	for _, group := range [][]StoreChange{p.Update, p.Delete} {
		for _, c := range group {
			if c.LocalEdits {
				edited = append(edited, "    "+c.ID+" at "+display(c.Path))
			}
		}
	}
	if len(edited) > 0 {
		lines = append(lines, "  WARNING: these items have local edits that will be lost:")
		lines = append(lines, edited...)
	}

	if len(p.Skipped) > 0 {
		lines = append(lines, "  Leave untouched (already in the store, differs from the source, not managed):")
		for _, c := range p.Skipped {
			lines = append(lines, "    "+display(c.Path))
		}
	}
	for _, c := range p.UpToDate {
		lines = append(lines, "  Already up to date: "+c.ID)
	}
	if len(p.Install)+len(p.Adopt)+len(p.Update)+len(p.Delete) == 0 {
		lines = append(lines, "  No store changes are planned.")
	}
	lines = append(lines, "  Only items recorded in the store manifest are overwritten or deleted.")
	return joinLines(lines)
}

// appendItemSettings lists what happens to each harness settings file when
// the settings item is updated or deleted.
func appendItemSettings(lines []string, c StoreChange, ctx harness.Context) []string {
	for _, p := range c.Settings {
		for _, line := range settingsLines(p, ctx) {
			lines = append(lines, "      "+line)
		}
	}
	return lines
}

// RenderMovePlan renders a store path change. configPath is where the new
// path is saved.
func RenderMovePlan(p MovePlan, ctx harness.Context, configPath string) string {
	display := func(path string) string { return harness.DisplayPath(path, ctx.Home) }
	lines := []string{"Settings plan:"}
	switch {
	case p.Switch != "":
		lines = append(lines,
			"  Use "+display(p.To)+" as the store.",
			"  "+display(p.From)+" is "+p.Switch+"; it stays where it is, and links into it are left alone.")
	case p.Exists:
		lines = append(lines,
			"  Move the store: "+display(p.From)+" → "+display(p.To),
			"  Across filesystems, the store is copied and checked, and the old copy is removed last.")
	default:
		lines = append(lines, "  "+display(p.From)+" does not exist; there is nothing to move.")
	}
	if len(p.Links) > 0 {
		lines = append(lines, "  Repoint these symlinks into the new store:")
		for _, link := range p.Links {
			lines = append(lines, "    "+display(link.Target)+" → "+display(link.To))
		}
	}
	lines = append(lines, "  Save the store path in "+configPath)
	return joinLines(lines)
}
