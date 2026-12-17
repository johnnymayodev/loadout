package plan

import (
	"fmt"
	"io"
	"path/filepath"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
)

// SyncPlan is every stale managed destination of the installed items, in
// every harness: copies that no longer match the store, and entries in the
// other form than their harness uses.
type SyncPlan struct {
	Instructions []harness.Harness
	Skills       []SkillCell
}

// Empty reports whether nothing needs a sync.
func (p SyncPlan) Empty() bool { return len(p.Instructions) == 0 && len(p.Skills) == 0 }

// Only keeps the destinations of the given harness IDs.
func (p SyncPlan) Only(ids map[string]bool) SyncPlan {
	out := SyncPlan{}
	for _, h := range p.Instructions {
		if ids[h.ID] {
			out.Instructions = append(out.Instructions, h)
		}
	}
	for _, c := range p.Skills {
		if ids[c.HarnessID] {
			out.Skills = append(out.Skills, c)
		}
	}
	return out
}

// Sync plans a sync of every stale managed destination. It never touches
// anything that is not a managed symlink or a recorded copy.
func Sync(ctx harness.Context) (SyncPlan, error) {
	p := SyncPlan{}
	installed, err := store.LoadInstalled(ctx.Store)
	if err != nil {
		return p, err
	}
	ledger, err := LoadLedger(ctx.Store)
	if err != nil {
		return p, err
	}
	if installed.Instructions {
		for _, h := range harness.WithInstructions(ctx.Harnesses) {
			status, err := ledger.Status(h.Target, ctx.SourceFile, h.Copy)
			if err != nil {
				return p, err
			}
			if status.State == harness.Managed && status.Stale {
				p.Instructions = append(p.Instructions, h)
			}
		}
	}
	for _, s := range installed.Skills {
		for _, h := range ctx.Harnesses {
			cell := SkillCell{
				Skill:       s.Name,
				HarnessID:   h.ID,
				HarnessName: h.Name,
				Source:      s.SourceDir,
				Target:      filepath.Join(h.SkillsDir, s.Name),
				Copy:        h.Copy,
			}
			status, err := ledger.Status(cell.Target, cell.Source, cell.Copy)
			if err != nil {
				return p, err
			}
			if status.State == harness.Managed && status.Stale {
				p.Skills = append(p.Skills, cell)
			}
		}
	}
	return p, nil
}

// RenderSyncPlan renders a sync plan, without a trailing newline. ApplySync
// runs exactly the syncs listed here.
func RenderSyncPlan(p SyncPlan, ctx harness.Context) string {
	lines := []string{"Sync plan:"}
	pairs := append(harnessPairs(p.Instructions, ctx), skillPairs(p.Skills)...)
	lines = appendSyncSection(lines, pairs, ctx)
	if p.Empty() {
		lines = append(lines, "  Every managed symlink and copy is in sync.")
	}
	lines = append(lines, "  Only managed symlinks and copies recorded in the store manifest are replaced.")
	return joinLines(lines)
}

// ApplySync replaces every destination in p, instructions first.
func ApplySync(p SyncPlan, ctx harness.Context, stdout, stderr io.Writer) error {
	if err := SyncLinks(p.Instructions, ctx, stdout, stderr); err != nil {
		return err
	}
	if err := SyncSkillLinks(p.Skills, ctx, stdout, stderr); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "synced %d destination(s)\n", len(p.Instructions)+len(p.Skills))
	return nil
}
