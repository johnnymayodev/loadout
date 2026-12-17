package plan

import (
	"fmt"
	"strings"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
)

// RenderLinkPlan renders the link plan the way the CLI prints it, without a
// trailing newline.
func RenderLinkPlan(p LinkPlan, ctx harness.Context) string {
	lines := []string{"Link plan:"}
	if len(p.ToCreate) > 0 {
		lines = append(lines, "  Create these "+entryNoun(harnessPairs(p.ToCreate, ctx))+" (creating missing parent directories if needed):")
		lines = appendLinkPairs(lines, p.ToCreate, ctx)
	}
	lines = appendSyncSection(lines, harnessPairs(p.ToSync, ctx), ctx)
	if len(p.AlreadyLinked) > 0 {
		lines = append(lines, "  Already linked:")
		lines = appendLinkPairs(lines, p.AlreadyLinked, ctx)
	}
	if len(p.ToCreate) == 0 && len(p.ToSync) == 0 {
		lines = append(lines, "  No symlinks need to be created.")
	}
	lines = append(lines, "  Existing files and unrelated symlinks will not be overwritten.")
	return joinLines(lines)
}

// RenderUnlinkPlan renders the unlink plan the way the CLI prints it.
func RenderUnlinkPlan(p UnlinkPlan, ctx harness.Context) string {
	lines := []string{"Unlink plan:"}
	if len(p.ToRemove) > 0 {
		lines = append(lines, "  Remove only these managed "+removeNoun(harnessPairs(p.ToRemove, ctx))+" (not their target files):")
		lines = appendLinkPairs(lines, p.ToRemove, ctx)
	}
	for _, h := range p.AlreadyAbsent {
		lines = append(lines, "  Already absent: "+harness.DisplayPath(h.Target, ctx.Home))
	}
	for _, h := range p.Untouched {
		lines = append(lines, "  Leave untouched (not a managed symlink): "+harness.DisplayPath(h.Target, ctx.Home))
	}
	if len(p.ToRemove) == 0 {
		lines = append(lines, "  No managed symlinks will be removed.")
	}
	lines = append(lines, "  Regular files and unrelated symlinks will be left untouched.")
	return joinLines(lines)
}

// RenderReconcilePlan renders the combined plan of an interactive selection.
func RenderReconcilePlan(p ReconcilePlan, ctx harness.Context) string {
	lines := []string{"Apply plan:"}
	if len(p.ToCreate) > 0 {
		lines = append(lines, "  Create these "+entryNoun(harnessPairs(p.ToCreate, ctx))+" (creating missing parent directories if needed):")
		lines = appendLinkPairs(lines, p.ToCreate, ctx)
	}
	lines = appendSyncSection(lines, harnessPairs(p.ToSync, ctx), ctx)
	if len(p.ToRemove) > 0 {
		lines = append(lines, "  Remove only these managed "+removeNoun(harnessPairs(p.ToRemove, ctx))+" (after confirmation):")
		lines = appendLinkPairs(lines, p.ToRemove, ctx)
	}
	if len(p.AlreadyLinked) > 0 {
		lines = append(lines, "  Keep already-linked destinations:")
		lines = appendLinkPairs(lines, p.AlreadyLinked, ctx)
	}
	for _, h := range p.AlreadyAbsent {
		lines = append(lines, "  Already absent: "+harness.DisplayPath(h.Target, ctx.Home))
	}
	for _, h := range p.Untouched {
		lines = append(lines, "  Leave untouched (not a managed symlink): "+harness.DisplayPath(h.Target, ctx.Home))
	}
	if len(p.ToCreate) == 0 && len(p.ToSync) == 0 && len(p.ToRemove) == 0 {
		lines = append(lines, "  No filesystem changes are planned.")
	}
	lines = append(lines, "  Existing files and unrelated symlinks will not be overwritten or removed.")
	return joinLines(lines)
}

// pair is one destination and the store item it holds, for rendering.
type pair struct {
	target, source string
	copy           bool
}

func harnessPairs(harnesses []harness.Harness, ctx harness.Context) []pair {
	pairs := make([]pair, 0, len(harnesses))
	for _, h := range harnesses {
		pairs = append(pairs, pair{target: h.Target, source: ctx.SourceFile, copy: h.Copy})
	}
	return pairs
}

func appendLinkPairs(lines []string, harnesses []harness.Harness, ctx harness.Context) []string {
	return appendPairs(lines, harnessPairs(harnesses, ctx), ctx)
}

// appendPairs lists symlinks as "target -> source" and copies as
// "target: copy of source".
func appendPairs(lines []string, pairs []pair, ctx harness.Context) []string {
	for _, p := range pairs {
		format := "    %s -> %s"
		if p.copy {
			format = "    %s: copy of %s"
		}
		lines = append(lines, fmt.Sprintf(format,
			harness.DisplayPath(p.target, ctx.Home),
			harness.DisplayPath(p.source, ctx.Home),
		))
	}
	return lines
}

// appendSyncSection lists stale managed destinations and the form each
// becomes.
func appendSyncSection(lines []string, pairs []pair, ctx harness.Context) []string {
	if len(pairs) == 0 {
		return lines
	}
	lines = append(lines, "  Sync these managed destinations from the store (changes made to copies are overwritten):")
	return appendPairs(lines, pairs, ctx)
}

func hasCopy(pairs []pair) bool {
	for _, p := range pairs {
		if p.copy {
			return true
		}
	}
	return false
}

// entryNoun names what a create section makes; it keeps the symlink-only
// wording when no copies are involved.
func entryNoun(pairs []pair) string {
	if hasCopy(pairs) {
		return "symlinks and copies"
	}
	return "symlinks"
}

// removeNoun names what a remove section deletes.
func removeNoun(pairs []pair) string {
	if hasCopy(pairs) {
		return "symlinks and copies"
	}
	return "symlink entries"
}

func joinLines(lines []string) string {
	return strings.Join(lines, "\n")
}
