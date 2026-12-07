package cli

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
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
}

// settingsFlow prepares the Settings tab from the current state.
func (s *tuiState) settingsFlow() ui.SettingsFlow {
	flow := ui.SettingsFlow{
		Store:      harness.DisplayPath(s.ctx.Store, s.ctx.Home),
		Repo:       s.cfg.Repo,
		ConfigPath: harness.DisplayPath(s.configPath, s.ctx.Home),
		Review:     s.settingsReview,
	}
	switch kind, err := store.Unusable(s.ctx.Store); {
	case err != nil:
		flow.Warning = "error: " + err.Error()
	case kind != "":
		flow.Warning = fmt.Sprintf("%s is %s. Choose a different store path.", flow.Store, kind)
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

func (s *tuiState) settingsReview(field ui.SettingsField, value string) (ui.Review, bool, error) {
	if field == ui.SettingStore {
		return s.storeReview(value)
	}
	return s.repoReview(value)
}

// storeReview plans moving the store to the typed path.
func (s *tuiState) storeReview(value string) (ui.Review, bool, error) {
	to, err := expandStorePath(value, s.ctx.Home)
	if err != nil {
		return ui.Review{}, false, err
	}
	if to == s.ctx.Store {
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
			ctx, err := harness.BuildContext(s.opts.LookupEnv, s.opts.Cwd, p.To)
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
// leading ~/ is the home directory, and anything else must be absolute.
func expandStorePath(value, home string) (string, error) {
	value = strings.TrimSpace(value)
	switch {
	case value == "":
		return "", errors.New("enter a store path")
	case value == "~":
		value = home
	case strings.HasPrefix(value, "~/"):
		value = filepath.Join(home, value[2:])
	case !filepath.IsAbs(value):
		return "", fmt.Errorf("store path must be absolute or start with ~/: %s", value)
	}
	return filepath.Clean(value), nil
}
