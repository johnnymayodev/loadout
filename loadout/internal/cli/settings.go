package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/plan"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

// tuiState is the context and config the tabbed program works on. Settings
// applies replace them, and every tab reads them when it is rebuilt.
type tuiState struct {
	ctx        harness.Context
	cfg        config.Config
	configPath string
	opts       Options
	flags      sourceFlags
	showAll    bool // --all: offer harnesses that were not detected too
}

// settingsFlow prepares the Settings tab from the current state.
func (s *tuiState) settingsFlow() ui.SettingsFlow {
	offered, detectErr := harness.VisibleSkills(s.ctx, s.showAll)
	flow := ui.SettingsFlow{
		Store:      harness.DisplayPath(s.ctx.Store, s.ctx.Home),
		Repo:       s.cfg.Repo,
		Harnesses:  copyChoices(offered),
		ConfigPath: harness.DisplayPath(s.configPath, s.ctx.Home),
		Review: func(field ui.SettingsField, value string) (ui.Review, bool, error) {
			return s.settingsReview(field, value, offered)
		},
	}
	switch kind, err := store.Unusable(s.ctx.Store); {
	case err != nil:
		flow.Warning = "error: " + err.Error()
	case kind != "":
		flow.Warning = fmt.Sprintf("%s is %s. Choose a different store path.", flow.Store, kind)
	case detectErr != nil:
		flow.Warning = "error: " + detectErr.Error()
	}
	switch {
	case s.flags.fromCheckout:
		flow.Note = "This run reads items from the checkout at " + s.flags.source + "; the saved repo applies to later runs."
	case s.flags.hasSource:
		flow.Note = "This run uses --source " + s.flags.source + "; the saved repo applies to later runs."
	case s.flags.hasRepo:
		flow.Note = "This run uses --repo " + s.flags.repo + "; the saved repo applies to later runs."
	}
	if repo, err := sourceRepo(s.cfg, s.flags); err == nil && !s.flags.hasSource {
		flow.Where = repo.String()
	}
	return flow
}

// settingsReview reviews an edited value. offered are the harnesses the Copy
// picker showed.
func (s *tuiState) settingsReview(field ui.SettingsField, value string, offered []harness.Harness) (ui.Review, bool, error) {
	switch field {
	case ui.SettingStore:
		return s.storeReview(value)
	case ui.SettingCopy:
		return s.copyReview(value, offered)
	}
	return s.repoReview(value)
}

// copyChoices lists the offered harnesses for the Settings Copy picker.
func copyChoices(harnesses []harness.Harness) []ui.CopyChoice {
	choices := make([]ui.CopyChoice, 0, len(harnesses))
	for _, h := range harnesses {
		choices = append(choices, ui.CopyChoice{ID: h.ID, Name: h.Name, Copy: h.Copy})
	}
	return choices
}

// copyValue lists the harnesses that hold copies, or "none".
func copyValue(harnesses []harness.Harness) string {
	var ids []string
	for _, h := range harnesses {
		if h.Copy {
			ids = append(ids, h.ID)
		}
	}
	if len(ids) == 0 {
		return "none"
	}
	return strings.Join(ids, ", ")
}

// parseCopyValue reads a comma- or space-separated list of harness IDs;
// "none" or an empty value selects no harness.
func parseCopyValue(value string, harnesses []harness.Harness) (map[string]bool, error) {
	fields := strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
	if len(fields) == 1 && fields[0] == "none" {
		fields = nil
	}
	known := harness.IDs(harnesses)
	chosen := make(map[string]bool, len(fields))
	for _, id := range fields {
		if !slices.Contains(known, id) {
			return nil, fmt.Errorf("unknown harness %q (known: %s)", id, strings.Join(known, ", "))
		}
		chosen[id] = true
	}
	return chosen, nil
}

// copyReview plans switching harnesses between symlinks and copies: it
// saves the choice as overrides of each harness's default, then converts the
// managed entries of the harnesses that changed. Harnesses that were not
// offered keep their current mode.
func (s *tuiState) copyReview(value string, offered []harness.Harness) (ui.Review, bool, error) {
	chosen, err := parseCopyValue(value, s.ctx.Harnesses)
	if err != nil {
		return ui.Review{}, false, err
	}
	offeredIDs := harness.IDs(offered)
	for _, h := range s.ctx.Harnesses {
		if !slices.Contains(offeredIDs, h.ID) {
			chosen[h.ID] = h.Copy
		}
	}
	defaults, err := harness.BuildContext(s.opts.LookupEnv, s.opts.Cwd, s.ctx.Store)
	if err != nil {
		return ui.Review{}, false, err
	}
	var overrides map[string]bool
	for _, h := range defaults.Harnesses {
		if chosen[h.ID] != h.Copy {
			if overrides == nil {
				overrides = make(map[string]bool)
			}
			overrides[h.ID] = chosen[h.ID]
		}
	}
	changed := make(map[string]bool)
	for _, h := range s.ctx.Harnesses {
		if chosen[h.ID] != h.Copy {
			changed[h.ID] = true
		}
	}
	if len(changed) == 0 {
		return ui.Review{}, false, nil
	}
	next := s.cfg
	next.Copy = overrides
	ctx, err := defaults.WithCopy(overrides)
	if err != nil {
		return ui.Review{}, false, err
	}
	syncPlan, err := plan.Sync(ctx)
	if err != nil {
		return ui.Review{}, false, err
	}
	syncPlan = syncPlan.Only(changed)

	var offeredNext []harness.Harness
	for _, h := range ctx.Harnesses {
		if slices.Contains(offeredIDs, h.ID) {
			offeredNext = append(offeredNext, h)
		}
	}

	configPath := harness.DisplayPath(s.configPath, s.ctx.Home)
	lines := []string{
		"Settings plan:",
		"  Copy: " + copyValue(offered) + " → " + copyValue(offeredNext),
		"  Save the copy setting in " + configPath,
	}
	if !syncPlan.Empty() {
		_, rest, _ := strings.Cut(plan.RenderSyncPlan(syncPlan, ctx), "\n")
		lines = append(lines, "  Then convert the managed entries of the changed harnesses:", rest)
	}
	return ui.Review{
		Text: strings.Join(lines, "\n"),
		Apply: func(stdout, stderr io.Writer) error {
			if err := config.Save(s.configPath, next); err != nil {
				return err
			}
			s.ctx, s.cfg = ctx, next
			fmt.Fprintf(stdout, "saved the copy setting in %s\n", configPath)
			if syncPlan.Empty() {
				return nil
			}
			if err := plan.ApplySync(syncPlan, ctx, stdout, stderr); err != nil {
				fmt.Fprintln(stderr, "The setting was saved; run `loadout sync` to finish converting.")
				return err
			}
			return nil
		},
	}, true, nil
}

// storeReview plans moving the store to the typed path.
func (s *tuiState) storeReview(value string) (ui.Review, bool, error) {
	to, err := expandStorePath(value, s.ctx.Home)
	if err != nil {
		return ui.Review{}, false, err
	}
	if harness.SamePath(to, s.ctx.Store) {
		return ui.Review{}, false, nil
	}
	p, err := plan.Move(s.ctx, to)
	if err != nil {
		return ui.Review{}, false, err
	}
	return ui.Review{
		Text: plan.RenderMovePlan(p, s.ctx, harness.DisplayPath(s.configPath, s.ctx.Home)),
		Apply: func(stdout, stderr io.Writer) error {
			next := s.cfg
			next.Store = p.To
			save := func() error { return config.Save(s.configPath, next) }
			if err := plan.ApplyMove(p, s.ctx, save, stdout, stderr); err != nil {
				return err
			}
			ctx, err := buildContext(s.opts, next, p.To)
			if err != nil {
				return err
			}
			s.ctx, s.cfg = ctx, next
			return nil
		},
	}, true, nil
}

// repoReview plans saving the typed repository.
func (s *tuiState) repoReview(value string) (ui.Review, bool, error) {
	repo, err := catalog.ParseRepo(strings.TrimSpace(value))
	if err != nil {
		return ui.Review{}, false, err
	}
	if current, err := catalog.ParseRepo(s.cfg.Repo); err == nil && current == repo {
		return ui.Review{}, false, nil
	}
	configPath := harness.DisplayPath(s.configPath, s.ctx.Home)
	return ui.Review{
		Text: strings.Join([]string{
			"Settings plan:",
			"  Repo: " + s.cfg.Repo + " → " + repo.String(),
			"  Save the repo in " + configPath,
		}, "\n"),
		Apply: func(stdout, stderr io.Writer) error {
			next := s.cfg
			next.Repo = repo.String()
			if err := config.Save(s.configPath, next); err != nil {
				return err
			}
			s.cfg = next
			fmt.Fprintf(stdout, "saved the repo %s in %s\n", next.Repo, configPath)
			return nil
		},
	}, true, nil
}

// expandStorePath turns the typed store path into an absolute path: a
// leading ~/ (or ~\ on Windows) is the home directory, and anything else must
// be absolute.
func expandStorePath(value, home string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", errors.New("enter a store path")
	case value == "~":
		value = home
	case len(value) > 1 && value[0] == '~' && os.IsPathSeparator(value[1]):
		value = filepath.Join(home, value[2:])
	case !filepath.IsAbs(value):
		return "", fmt.Errorf("store path must be absolute or start with ~/: %s", value)
	}
	return filepath.Clean(value), nil
}
