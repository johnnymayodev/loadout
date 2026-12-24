package ui

import (
	"errors"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
)

// settingsRecorder is a Settings flow whose saved values change when a
// review is applied, like the real one.
type settingsRecorder struct {
	store, repo string
	reviews     []string // field=value of each Review call
	builds      int
}

func (r *settingsRecorder) flow() SettingsFlow {
	r.builds++
	return SettingsFlow{
		Store:      r.store,
		Repo:       r.repo,
		ConfigPath: "~/.config/loadout/config.json",
		Where:      r.repo,
		Review: func(field SettingsField, value string) (Review, bool, error) {
			r.reviews = append(r.reviews, []string{"store", "repo", "copy"}[field]+"="+value)
			switch {
			case value == "bad":
				return Review{}, false, errors.New("invalid value")
			case field == SettingStore && value == r.store, field == SettingRepo && value == r.repo:
				return Review{}, false, nil
			}
			return Review{Text: "Settings plan:\n  " + value, Apply: func(stdout, _ io.Writer) error {
				if field == SettingStore {
					r.store = value
				} else {
					r.repo = value
				}
				io.WriteString(stdout, "saved "+value+"\n")
				return nil
			}}, true, nil
		},
	}
}

func newSettingsTabs(t *testing.T, rec *settingsRecorder, fetches *[]string) *tabsModel {
	t.Helper()
	src := testSource(t)
	m := newTabs(TabsFlow{
		Catalog: CatalogFlow{
			Where: rec.repo,
			Store: rec.store,
			Fetch: func() (*catalog.Source, error) {
				*fetches = append(*fetches, rec.repo)
				return src, nil
			},
			Entries: func(*catalog.Source) ([]CatalogEntry, error) { return nil, nil },
		},
		Settings: rec.flow,
		Start:    TabSettings,
	})
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m
}

func keyCtrlU() tea.KeyPressMsg { return tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl} }

// typeValue replaces the input's value by typing.
func typeValue(m tea.Model, value string) {
	press(m, keyCtrlU())
	for _, r := range value {
		press(m, keyRune(r))
	}
}

func TestSettingsTab(t *testing.T) {
	rec := &settingsRecorder{store: "~/.loadout", repo: "me/agents@main"}
	var fetches []string
	m := newSettingsTabs(t, rec, &fetches)
	m.settings.Warning = "~/.loadout is a git clone. Choose a different store path."
	m.settings.Note = "This run uses --repo x/y@main; the saved repo applies to later runs."

	view := viewText(m)
	for _, want := range []string{
		"Catalog  Harnesses  [Settings]",
		"Choose where your store lives and which repository the Catalog uses.",
		"❯ Store  ~/.loadout",
		"  Repo   me/agents@main",
		"~/.loadout is a git clone. Choose a different store path.",
		"This run uses --repo x/y@main",
		"Saved in ~/.config/loadout/config.json",
		"enter edit",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
	press(m, keyRune('j'))
	if m.settingsRow != 1 {
		t.Fatalf("row = %d after j", m.settingsRow)
	}
	press(m, keyRune('3'))
	if m.tab != TabSettings {
		t.Fatalf("tab = %v after 3", m.tab)
	}
}

func TestSettingsEditing(t *testing.T) {
	rec := &settingsRecorder{store: "~/.loadout", repo: "me/agents@main"}
	var fetches []string
	m := newSettingsTabs(t, rec, &fetches)

	press(m, keyEnter())
	if !m.editing || m.input.Value() != "~/.loadout" {
		t.Fatalf("editing = %v, value = %q", m.editing, m.input.Value())
	}
	if view := viewText(m); !strings.Contains(view, "enter review") || !strings.Contains(view, "esc cancel") {
		t.Errorf("edit help missing:\n%s", view)
	}
	// Keys that switch tabs or quit elsewhere are typed while editing.
	press(m, keyRune('q'), keyRune('2'), keyTab())
	if m.tab != TabSettings || m.input.Value() != "~/.loadoutq2" {
		t.Fatalf("tab = %v, value = %q", m.tab, m.input.Value())
	}

	typeValue(m, "bad")
	press(m, keyEnter())
	if !m.editing || !strings.Contains(viewText(m), "error: invalid value") {
		t.Fatalf("invalid value: editing = %v:\n%s", m.editing, viewText(m))
	}
	press(m, keyRune('x'))
	if strings.Contains(viewText(m), "invalid value") {
		t.Error("error still shown after typing")
	}

	press(m, keyEsc())
	if m.editing || m.screen != screenTab {
		t.Fatalf("esc: editing = %v, screen = %v", m.editing, m.screen)
	}
	if !strings.Contains(viewText(m), "❯ Store  ~/.loadout") {
		t.Errorf("esc changed the value:\n%s", viewText(m))
	}

	press(m, keyEnter(), keyEnter())
	if m.editing || m.status != statusNoChanges {
		t.Fatalf("unchanged: editing = %v, status = %q", m.editing, m.status)
	}
}

func TestSettingsApplyRefetches(t *testing.T) {
	rec := &settingsRecorder{store: "~/.loadout", repo: "me/agents@main"}
	var fetches []string
	m := newSettingsTabs(t, rec, &fetches)

	press(m, keyRune('j'), keyEnter())
	typeValue(m, "you/agents@dev")
	press(m, keyEnter())
	if m.screen != screenReview || !strings.Contains(viewText(m), "Settings plan:") {
		t.Fatalf("screen = %v:\n%s", m.screen, viewText(m))
	}
	press(m, keyEnter())
	if m.screen != screenResult || !strings.Contains(viewText(m), "saved you/agents@dev") {
		t.Fatalf("after apply:\n%s", viewText(m))
	}

	cmd := press(m, keyRune('x'))
	if m.screen != screenTab || !strings.Contains(viewText(m), "Repo   you/agents@dev") {
		t.Fatalf("after result:\n%s", viewText(m))
	}
	if !m.loading || m.flow.Catalog.Where != "you/agents@dev" || cmd == nil {
		t.Fatalf("loading = %v, where = %q, cmd = %v", m.loading, m.flow.Catalog.Where, cmd)
	}
	m.Update(cmd())
	if m.loading || len(fetches) != 1 || fetches[0] != "you/agents@dev" {
		t.Fatalf("loading = %v, fetches = %v", m.loading, fetches)
	}

	// A download of a source that is no longer current is ignored.
	m.loading = true
	m.Update(catalogLoadedMsg{where: "me/agents@main"})
	if !m.loading {
		t.Error("a stale download finished the load")
	}
}

func TestSettingsStoreApplyUpdatesCatalog(t *testing.T) {
	rec := &settingsRecorder{store: "~/.loadout", repo: "me/agents@main"}
	var fetches []string
	m := newSettingsTabs(t, rec, &fetches)

	press(m, keyEnter())
	typeValue(m, "~/store")
	press(m, keyEnter(), keyEnter())
	if cmd := press(m, keyRune('x')); cmd != nil {
		t.Error("a store change started a download")
	}
	if m.flow.Catalog.Store != "~/store" || !strings.Contains(viewText(m), "Store  ~/store") {
		t.Fatalf("store = %q:\n%s", m.flow.Catalog.Store, viewText(m))
	}
	if rec.builds != 2 {
		t.Errorf("Settings built %d times, want 2", rec.builds)
	}
}

func TestSettingsCopyPicker(t *testing.T) {
	rec := &settingsRecorder{store: "~/.loadout", repo: "me/agents@main"}
	var fetches []string
	m := newSettingsTabs(t, rec, &fetches)
	m.settings.Harnesses = []CopyChoice{
		{ID: "claude", Name: "Claude Code"},
		{ID: "codex", Name: "Codex"},
		{ID: "antigravity", Name: "Antigravity", Copy: true},
	}
	if view := viewText(m); !strings.Contains(view, "  Copy   antigravity") {
		t.Fatalf("copy row missing:\n%s", view)
	}

	press(m, keyRune('j'), keyRune('j'), keyEnter())
	if !m.picking || m.editing {
		t.Fatalf("picking = %v, editing = %v", m.picking, m.editing)
	}
	view := viewText(m)
	for _, want := range []string{"❯ [ ] Claude Code (claude)", "[ ] Codex (codex)", "[x] Antigravity (antigravity)", "space toggle", "esc cancel"} {
		if !strings.Contains(view, want) {
			t.Errorf("picker missing %q:\n%s", want, view)
		}
	}

	// Tab and quit keys do nothing while picking.
	press(m, keyRune('q'), keyRune('2'), keyTab())
	if m.tab != TabSettings || !m.picking {
		t.Fatalf("tab = %v, picking = %v", m.tab, m.picking)
	}

	// esc discards the picks.
	press(m, keySpace(), keyEsc())
	if m.picking || len(rec.reviews) != 0 {
		t.Fatalf("esc: picking = %v, reviews = %v", m.picking, rec.reviews)
	}

	// Toggle claude on and antigravity off (moving up wraps), then review.
	press(m, keyEnter(), keySpace(), keyRune('k'), keySpace(), keyEnter())
	if len(rec.reviews) != 1 || rec.reviews[0] != "copy=claude" {
		t.Fatalf("reviews = %v", rec.reviews)
	}
	if m.picking || m.screen != screenReview {
		t.Fatalf("picking = %v, screen = %v", m.picking, m.screen)
	}

	// No picks reviews "none".
	press(m, keyEsc())
	press(m, keyEnter(), keyRune('j'), keyRune('j'), keySpace(), keyEnter())
	if got := rec.reviews[len(rec.reviews)-1]; got != "copy=none" {
		t.Fatalf("last review = %q", got)
	}
}

func TestSettingsCopyPickerError(t *testing.T) {
	m := newSettingsTabs(t, &settingsRecorder{}, new([]string))
	m.settings.Harnesses = []CopyChoice{{ID: "claude", Name: "Claude Code"}}
	m.settings.Review = func(SettingsField, string) (Review, bool, error) {
		return Review{}, false, errors.New("cannot convert")
	}
	press(m, keyRune('j'), keyRune('j'), keyEnter(), keyEnter())
	if !m.picking || !strings.Contains(viewText(m), "error: cannot convert") {
		t.Fatalf("picking = %v:\n%s", m.picking, viewText(m))
	}
	press(m, keySpace())
	if strings.Contains(viewText(m), "cannot convert") {
		t.Error("error still shown after toggling")
	}
}

func TestSettingsCopyPickerNoHarnesses(t *testing.T) {
	m := newSettingsTabs(t, &settingsRecorder{}, new([]string))
	press(m, keyRune('j'), keyRune('j'), keyEnter(), keyRune('j'), keySpace())
	if view := viewText(m); !m.picking || !strings.Contains(view, "No supported harnesses were detected.") {
		t.Fatalf("picking = %v:\n%s", m.picking, view)
	}
	press(m, keyEsc())
	if m.picking {
		t.Error("esc did not close the picker")
	}
}
