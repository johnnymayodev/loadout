package cli

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/plan"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

// The settings commands merge settings/claude.json into Claude Code's own
// settings file. They have nothing to do with the Settings tab, which holds
// loadout's configuration.

// settingsMode identifies the flow one "settings" invocation selects.
type settingsMode int

const (
	settingsModeList settingsMode = iota
	settingsModeLink
	settingsModeReplace
	settingsModeUnlink
	settingsModeHelp
)

// parseSettingsInvocation parses the arguments after "settings".
func parseSettingsInvocation(args []string) (settingsMode, bool) {
	switch strings.Join(args, " ") {
	case "--list":
		return settingsModeList, true
	case "link":
		return settingsModeLink, true
	case "link --replace":
		return settingsModeReplace, true
	case "unlink":
		return settingsModeUnlink, true
	case "-h", "--help":
		return settingsModeHelp, true
	}
	return 0, false
}

func settingsCommand(ctx harness.Context, p ui.Prompter, mode settingsMode) error {
	for _, h := range harness.WithSettings(ctx.Harnesses) {
		var err error
		switch mode {
		case settingsModeUnlink:
			err = settingsUnlinkFlow(ctx, p, h)
		case settingsModeList:
			err = settingsListFlow(ctx, p, h)
		default:
			err = settingsLinkFlow(ctx, p, h, mode == settingsModeReplace)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func requireSettings(ctx harness.Context) error {
	installed, err := store.LoadInstalled(ctx.Store)
	if err != nil {
		return err
	}
	if !installed.Settings {
		return fmt.Errorf("%s is not in the store; download it with loadout catalog", harness.SettingsFileName)
	}
	return nil
}

// settingsListFlow prints what a link would do, and changes nothing.
func settingsListFlow(ctx harness.Context, p ui.Prompter, h harness.Harness) error {
	if err := requireSettings(ctx); err != nil {
		return err
	}
	linked, err := plan.SettingsLinked(ctx, h)
	if err != nil {
		return err
	}
	settingsPlan, err := plan.SettingsLink(ctx, h, false)
	if err != nil {
		return err
	}
	state := "not linked"
	if linked {
		state = "linked"
	}
	fmt.Fprintf(p.Out, "%s into %s: %s\n", harness.SettingsFileName, h.Name, state)
	fmt.Fprintln(p.Out, plan.RenderSettingsPlan(settingsPlan, ctx))
	fmt.Fprintln(p.Out, "No changes made.")
	return nil
}

// settingsLinkFlow merges the settings into h's settings file. Conflicts that
// were left alone make the run fail, after everything else was merged.
func settingsLinkFlow(ctx harness.Context, p ui.Prompter, h harness.Harness, replace bool) error {
	if err := requireSettings(ctx); err != nil {
		return err
	}
	settingsPlan, err := plan.SettingsLink(ctx, h, replace)
	if err != nil {
		return err
	}
	planText := plan.RenderSettingsPlan(settingsPlan, ctx)
	if settingsPlan.Empty() {
		fmt.Fprintln(p.Out, planText)
		fmt.Fprintln(p.Out, "No changes made.")
		return conflictError(settingsPlan)
	}
	if !settingsPlan.Result.Changed {
		// Only loadout's own record changes, so there is nothing to confirm.
		fmt.Fprintln(p.Out, planText)
	} else {
		confirmed, err := p.Confirm(planText, `Type "yes" to make the changes listed above: `, "Confirmation received; changing the settings file.", "")
		if err != nil || !confirmed {
			return err
		}
	}
	if err := plan.ApplySettings(settingsPlan, ctx, p.Out); err != nil {
		return err
	}
	return conflictError(settingsPlan)
}

func conflictError(p plan.SettingsPlan) error {
	if n := len(p.Result.Conflicts); n > 0 {
		return fmt.Errorf("%d setting(s) already have a different value and were left alone; `loadout settings link --replace` replaces them", n)
	}
	return nil
}

// settingsUnlinkFlow removes what loadout added to h's settings file.
func settingsUnlinkFlow(ctx harness.Context, p ui.Prompter, h harness.Harness) error {
	linked, err := plan.SettingsLinked(ctx, h)
	if err != nil {
		return err
	}
	if !linked {
		fmt.Fprintf(p.Out, "%s is not linked into %s.\n", harness.SettingsFileName, h.Name)
		fmt.Fprintln(p.Out, "No changes made.")
		return nil
	}
	settingsPlan, err := plan.SettingsUnlink(ctx, h)
	if err != nil {
		return err
	}
	confirmed, err := p.Confirm(plan.RenderSettingsPlan(settingsPlan, ctx), "", "Confirmation received; removing loadout's settings.", "removal requires interactive confirmation; no changes made")
	if err != nil || !confirmed {
		return err
	}
	return plan.ApplySettings(settingsPlan, ctx, p.Out)
}

// addSettingsRow adds the settings row to the matrix, below the
// instructions, when one of its harnesses takes settings. A settings file
// that cannot be merged into is a conflict cell with the reason.
func addSettingsRow(ctx harness.Context, matrix *ui.SkillsMatrix) error {
	if len(harness.WithSettings(matrix.Harnesses)) == 0 {
		return nil
	}
	at := 0
	if hasRow(*matrix, ui.InstructionsRow) {
		at = 1
	}
	matrix.Skills = slices.Insert(matrix.Skills, at, ui.SettingsRow)
	for _, h := range matrix.Harnesses {
		cell := ui.MatrixCell{
			Skill:       ui.SettingsRow,
			HarnessID:   h.ID,
			HarnessName: h.Name,
			Source:      harness.SettingsFileName,
			Target:      h.Settings,
			State:       harness.Absent,
		}
		if h.Settings == "" {
			cell.Unavailable = "These settings are only for Claude Code."
			matrix.Cells[cell.Key()] = cell
			continue
		}
		linked, err := plan.SettingsLinked(ctx, h)
		if err != nil {
			return err
		}
		settingsPlan, err := plan.SettingsLink(ctx, h, false)
		switch {
		case err != nil:
			cell.State, cell.Problem = harness.Path, err.Error()
			if cause := errors.Unwrap(err); cause != nil {
				cell.Problem = cause.Error()
			}
		case linked:
			cell.State, cell.Stale = harness.Managed, settingsPlan.Result.Changed
			matrix.Initial[cell.Key()] = true
		}
		cell.Conflicts = len(settingsPlan.Result.Conflicts)
		matrix.Cells[cell.Key()] = cell
	}
	return nil
}

// matrixSettingsPlans plans the settings row of a Harnesses tab selection.
func matrixSettingsPlans(matrix ui.SkillsMatrix, selected map[string]bool, ctx harness.Context) ([]plan.SettingsPlan, error) {
	if !hasRow(matrix, ui.SettingsRow) {
		return nil, nil
	}
	var plans []plan.SettingsPlan
	for _, h := range harness.WithSettings(matrix.Harnesses) {
		cell, ok := matrix.Cell(ui.SettingsRow, h.ID)
		if !ok || !cell.Selectable() {
			continue
		}
		linked := cell.State == harness.Managed
		var p plan.SettingsPlan
		var err error
		switch on := selected[skill.CellKey(ui.SettingsRow, h.ID)]; {
		case on && (!linked || cell.Stale):
			p, err = plan.SettingsLink(ctx, h, false)
		case !on && linked:
			p, err = plan.SettingsUnlink(ctx, h)
		default:
			continue
		}
		if err != nil {
			return nil, err
		}
		if !p.Empty() {
			plans = append(plans, p)
		}
	}
	return plans, nil
}

func applySettingsPlans(plans []plan.SettingsPlan, ctx harness.Context, stdout io.Writer) error {
	for _, p := range plans {
		if err := plan.ApplySettings(p, ctx, stdout); err != nil {
			return err
		}
	}
	return nil
}
