package ui

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
)

func testSource(t *testing.T) *catalog.Source {
	t.Helper()
	src, err := catalog.LocalSource(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return src
}

// testEntries covers every row kind: installed with an update and local
// edits, installed and current, not installed, unavailable, and installed
// but gone from the source.
func testEntries() []CatalogEntry {
	return []CatalogEntry{
		{ID: "instructions", Name: "AGENTS.global.md", Group: "instructions", Installed: true, Update: true},
		{ID: "skills/global/architect", Name: "architect", Group: "global", Installed: true},
		{ID: "skills/global/council", Name: "council", Group: "global", Unmanaged: true},
		{ID: "skills/global/why", Name: "why", Group: "global", Installed: true, Update: true, LocalEdits: true},
		{ID: "skills/go/dup", Name: "dup", Group: "go", Unavailable: "skill name also used in skills/global"},
		{ID: "skills/go/old", Name: "old", Group: "go", Installed: true, NotInSource: true},
	}
}

// tabsRecorder records the calls a tabs model makes to its flow.
type tabsRecorder struct {
	requests     []CatalogRequest
	entryCalls   int
	harnessCalls int
	applyErr     error
}

func newTestTabs(t *testing.T, rec *tabsRecorder, harnesses WizardFlow) *tabsModel {
	t.Helper()
	src := testSource(t)
	flow := TabsFlow{
		Catalog: CatalogFlow{
			Where:  "local:/src",
			Store:  "~/.loadout",
			Source: src,
			Entries: func(*catalog.Source) ([]CatalogEntry, error) {
				rec.entryCalls++
				return testEntries(), nil
			},
			Review: func(_ *catalog.Source, req CatalogRequest) (Review, bool, error) {
				rec.requests = append(rec.requests, req)
				return Review{Text: "Store plan: ~/.loadout", Apply: func(stdout, _ io.Writer) error {
					io.WriteString(stdout, "Downloaded skills/global/council\n")
					return rec.applyErr
				}}, true, nil
			},
		},
		Entries: testEntries(),
		Harnesses: func() WizardFlow {
			rec.harnessCalls++
			return harnesses
		},
	}
	m := newTabs(flow)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	return m
}

func press(m tea.Model, keys ...tea.KeyPressMsg) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		_, cmd = m.Update(k)
	}
	return cmd
}

func keyTab() tea.KeyPressMsg      { return tea.KeyPressMsg{Code: tea.KeyTab} }
func keyShiftTab() tea.KeyPressMsg { return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift} }

func TestTabsSwitching(t *testing.T) {
	m := newTestTabs(t, &tabsRecorder{}, WizardFlow{Ctx: testContext(t)})
	if m.tab != TabCatalog || !strings.Contains(viewText(m), "[Catalog]  Harnesses") {
		t.Fatalf("tab = %v, want Catalog first:\n%s", m.tab, viewText(m))
	}
	press(m, keyTab())
	if m.tab != TabHarnesses || !strings.Contains(viewText(m), "Catalog  [Harnesses]") {
		t.Fatalf("tab = %v after tab:\n%s", m.tab, viewText(m))
	}
	press(m, keyShiftTab())
	if m.tab != TabCatalog {
		t.Fatalf("tab = %v after shift+tab", m.tab)
	}
	press(m, keyRune('2'))
	if m.tab != TabHarnesses {
		t.Fatalf("tab = %v after 2", m.tab)
	}
	press(m, keyRune('1'))
	if m.tab != TabCatalog {
		t.Fatalf("tab = %v after 1", m.tab)
	}
}

func TestCatalogRowsAndMarks(t *testing.T) {
	m := newTestTabs(t, &tabsRecorder{}, WizardFlow{})
	view := viewText(m)
	for _, want := range []string{
		"Download, update, or delete items in your store.",
		"Source: local:",
		"── instructions ──",
		"[x] AGENTS.global.md",
		"↑ update",
		"── global ──",
		"[ ] council",
		"(local edits)",
		"── go ──",
		"dup (unavailable)",
		"No pending changes",
		"space toggle",
		"U update all",
		"q quit",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("catalog view missing %q:\n%s", want, view)
		}
	}

	press(m, keyRune('u'))          // instructions: update
	press(m, keyDown(), keySpace()) // architect: delete
	press(m, keyRune('u'))          // no update for architect: no-op
	press(m, keyDown(), keySpace()) // council: download
	press(m, keyDown(), keySpace()) // why: delete
	press(m, keyRune('U'))          // why stays a delete
	press(m, keyDown(), keySpace()) // dup: unavailable, no-op
	want := map[string]mark{
		"instructions":            markUpdate,
		"skills/global/architect": markDelete,
		"skills/global/council":   markInstall,
		"skills/global/why":       markDelete,
	}
	if len(m.marks) != len(want) {
		t.Fatalf("marks = %v, want %v", m.marks, want)
	}
	for id, mk := range want {
		if m.marks[id] != mk {
			t.Errorf("mark %s = %v, want %v", id, m.marks[id], mk)
		}
	}
	view = viewText(m)
	for _, s := range []string{"[↑] AGENTS.global.md", "[-] architect", "[+] council", "[-] why", "1 to download, 1 to update, 2 to delete", "skill name also used in skills/global"} {
		if !strings.Contains(view, s) {
			t.Errorf("view missing %q:\n%s", s, view)
		}
	}

	press(m, keyRune('r'))
	if len(m.marks) != 0 {
		t.Fatalf("marks after reset = %v", m.marks)
	}
	press(m, keyRune('U'))
	if len(m.marks) != 2 || m.marks["instructions"] != markUpdate || m.marks["skills/global/why"] != markUpdate {
		t.Fatalf("marks after U = %v, want both updates", m.marks)
	}
}

func assertMarks(t *testing.T, got, want map[string]mark) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("marks = %v, want %v", got, want)
	}
	for id, mk := range want {
		if got[id] != mk {
			t.Errorf("mark %s = %v, want %v", id, got[id], mk)
		}
	}
}

func TestCatalogBulkSelection(t *testing.T) {
	t.Run("all and none", func(t *testing.T) {
		m := newTestTabs(t, &tabsRecorder{}, WizardFlow{})
		// Add an installed+Unavailable entry to confirm deselect marks it for delete.
		m.entries = append(m.entries, CatalogEntry{
			ID: "skills/go/conflict", Name: "conflict", Group: "go", Installed: true, Unavailable: "duplicate",
		})
		// Seed a delete and an update before pressing 'a'.
		m.marks["skills/global/architect"] = markDelete
		m.marks["skills/global/why"] = markUpdate

		press(m, keyRune('a'))
		assertMarks(t, m.marks, map[string]mark{
			"skills/global/council": markInstall,
			"skills/global/why":     markUpdate,
		})

		// 'n' deselects every installed item (including update, NotInSource,
		// LocalEdits, installed+Unavailable) and clears markInstall.
		press(m, keyRune('n'))
		assertMarks(t, m.marks, map[string]mark{
			"instructions":            markDelete,
			"skills/global/architect": markDelete,
			"skills/global/why":       markDelete,
			"skills/go/old":           markDelete,
			"skills/go/conflict":      markDelete,
		})

		// Uppercase 'A' and 'N' match too.
		press(m, keyRune('A'))
		assertMarks(t, m.marks, map[string]mark{
			"skills/global/council": markInstall,
		})
		press(m, keyRune('N'))
		assertMarks(t, m.marks, map[string]mark{
			"instructions":            markDelete,
			"skills/global/architect": markDelete,
			"skills/global/why":       markDelete,
			"skills/go/old":           markDelete,
			"skills/go/conflict":      markDelete,
		})
	})

	t.Run("toggle group", func(t *testing.T) {
		m := newTestTabs(t, &tabsRecorder{}, WizardFlow{})
		m.entries = append(m.entries, CatalogEntry{
			ID: "skills/blocked/dup", Name: "dup", Group: "blocked", Unavailable: "duplicate",
		})

		// Focus global (partially selected: architect & why installed, council not).
		m.marks["skills/global/why"] = markUpdate
		m.cursor = 1 // skills/global/architect
		press(m, keyRune('g'))
		assertMarks(t, m.marks, map[string]mark{
			"skills/global/council": markInstall,
			"skills/global/why":     markUpdate,
		})

		// Pressing g again deselects the whole global group without touching others.
		press(m, keyRune('g'))
		assertMarks(t, m.marks, map[string]mark{
			"skills/global/architect": markDelete,
			"skills/global/why":       markDelete,
		})

		// Pressing g on single-item group "instructions" toggles it independently.
		m.cursor = 0
		press(m, keyRune('g'))
		if m.marks["instructions"] != markDelete {
			t.Fatalf("g on instructions = %v, want markDelete", m.marks)
		}
		press(m, keyRune('g'))
		if _, ok := m.marks["instructions"]; ok {
			t.Fatalf("second g on instructions left mark: %v", m.marks)
		}

		// Pressing g on a group with only uninstalled+Unavailable items is a no-op.
		before := len(m.marks)
		m.cursor = len(m.entries) - 1
		press(m, keyRune('g'))
		if len(m.marks) != before {
			t.Fatalf("g on unselectable group changed marks: %v", m.marks)
		}
	})

	t.Run("guards and empty", func(t *testing.T) {
		// Loading state ignores g, a, n.
		m := newTabs(TabsFlow{
			Catalog: CatalogFlow{
				Where: "me/agents@main",
				Fetch: func() (*catalog.Source, error) { return testSource(t), nil },
			},
			Entries: testEntries(),
		})
		press(m, keyRune('g'), keyRune('a'), keyRune('n'))
		if len(m.marks) != 0 {
			t.Fatalf("bulk keys marked while loading: %v", m.marks)
		}

		// List error ignores g, a, n.
		m = newTestTabs(t, &tabsRecorder{}, WizardFlow{})
		m.listErr = errors.New("bad tree")
		press(m, keyRune('g'), keyRune('a'), keyRune('n'))
		if len(m.marks) != 0 {
			t.Fatalf("bulk keys marked with listErr: %v", m.marks)
		}

		// Empty entries is a safe no-op.
		empty := newTabs(TabsFlow{Catalog: CatalogFlow{Where: "local:/src", Store: "~/.loadout"}})
		press(empty, keyRune('g'), keyRune('a'), keyRune('n'))
		if len(empty.marks) != 0 {
			t.Fatalf("bulk keys marked empty catalog: %v", empty.marks)
		}
	})

	t.Run("help", func(t *testing.T) {
		m := newTestTabs(t, &tabsRecorder{}, WizardFlow{})
		short := viewText(m)
		for _, absent := range []string{"toggle group", "select all", "select none"} {
			if strings.Contains(short, absent) {
				t.Errorf("short help should stay compact, unexpectedly contains %q:\n%s", absent, short)
			}
		}

		press(m, keyRune('?'))
		full := viewText(m)
		for _, want := range []string{"g", "toggle group", "a", "select all", "n", "select none"} {
			if !strings.Contains(full, want) {
				t.Errorf("full help missing %q:\n%s", want, full)
			}
		}
	})
}

func TestCatalogDetails(t *testing.T) {
	m := newTestTabs(t, &tabsRecorder{}, WizardFlow{})
	cases := map[int]string{
		2: "Present in the store but not managed (download adopts it if identical).",
		4: "skill name also used in skills/global",
		5: "Installed, but the source no longer offers it.",
	}
	for cursor, want := range cases {
		m.cursor = cursor
		if !strings.Contains(flatText(m), want) {
			t.Errorf("cursor %d: view missing %q:\n%s", cursor, want, viewText(m))
		}
	}
}

func TestCatalogReviewApplyAndReload(t *testing.T) {
	rec := &tabsRecorder{}
	m := newTestTabs(t, rec, WizardFlow{})
	press(m, keyEnter())
	if m.screen != screenTab || !strings.Contains(viewText(m), "No changes to review.") || len(rec.requests) != 0 {
		t.Fatalf("enter without marks: screen = %v, requests = %v\n%s", m.screen, rec.requests, viewText(m))
	}

	press(m, keyDown(), keyDown(), keySpace(), keyRune('U'), keyEnter())
	if m.screen != screenReview || !strings.Contains(viewText(m), "Store plan: ~/.loadout") {
		t.Fatalf("screen = %v, want the review:\n%s", m.screen, viewText(m))
	}
	got := rec.requests[0]
	if strings.Join(got.Install, ",") != "skills/global/council" || strings.Join(got.Update, ",") != "instructions,skills/global/why" || len(got.Delete) != 0 {
		t.Fatalf("request = %+v", got)
	}

	press(m, keyEsc())
	if m.screen != screenTab || len(m.marks) != 3 {
		t.Fatalf("esc in review: screen = %v, marks = %v", m.screen, m.marks)
	}

	entries, harnesses := rec.entryCalls, rec.harnessCalls
	if cmd := press(m, keyEnter(), keyEnter()); cmd != nil {
		t.Fatal("apply should stay in the program")
	}
	if m.screen != screenResult || !strings.Contains(viewText(m), "Applied.") || !strings.Contains(viewText(m), "Downloaded skills/global/council") {
		t.Fatalf("screen = %v, want the result:\n%s", m.screen, viewText(m))
	}
	if !strings.Contains(viewText(m), "any key back") {
		t.Errorf("result help missing:\n%s", viewText(m))
	}
	press(m, keyRune('x'))
	if m.screen != screenTab || len(m.marks) != 0 || rec.entryCalls != entries+1 || rec.harnessCalls != harnesses+1 {
		t.Fatalf("after result: screen = %v, marks = %v, entry calls %d→%d, harness calls %d→%d",
			m.screen, m.marks, entries, rec.entryCalls, harnesses, rec.harnessCalls)
	}
	if len(m.outputs) != 1 || m.outputs[0] != "Downloaded skills/global/council" || m.failed {
		t.Fatalf("outputs = %q, failed = %v", m.outputs, m.failed)
	}
}

func TestCatalogApplyFailure(t *testing.T) {
	rec := &tabsRecorder{applyErr: errors.New("disk full")}
	m := newTestTabs(t, rec, WizardFlow{})
	press(m, keyDown(), keyDown(), keySpace(), keyEnter(), keyEnter())
	if !strings.Contains(viewText(m), "Apply failed.") || !strings.Contains(viewText(m), "error: disk full") || !m.failed {
		t.Fatalf("failed = %v:\n%s", m.failed, viewText(m))
	}
	if m.outputs[0] != "Downloaded skills/global/council\nerror: disk full" {
		t.Fatalf("output = %q", m.outputs[0])
	}
}

func TestTabsPendingBlocksSwitchAndQuit(t *testing.T) {
	m := newTestTabs(t, &tabsRecorder{}, WizardFlow{Ctx: testContext(t)})
	press(m, keyDown(), keySpace())
	press(m, keyTab())
	if m.tab != TabCatalog || !strings.Contains(flatText(m), statusBlocked) {
		t.Fatalf("tab = %v, want blocked:\n%s", m.tab, viewText(m))
	}
	press(m, keyRune('2'))
	if m.tab != TabCatalog {
		t.Fatal("2 switched tabs with pending marks")
	}

	if cmd := press(m, keyRune('q')); cmd != nil || !strings.Contains(flatText(m), statusQuit) {
		t.Fatalf("first q should warn:\n%s", viewText(m))
	}
	press(m, keyDown()) // a non-quit key clears the warning
	if strings.Contains(flatText(m), statusQuit) {
		t.Fatal("warning survived another key")
	}
	if cmd := press(m, keyEsc()); cmd != nil {
		t.Fatal("esc after a cleared warning should warn again")
	}
	assertQuits(t, press(m, keyCtrlC()))
	if m.err != nil || len(m.outputs) != 0 {
		t.Fatalf("err = %v, outputs = %v", m.err, m.outputs)
	}

	clean := newTestTabs(t, &tabsRecorder{}, WizardFlow{Ctx: testContext(t)})
	assertQuits(t, press(clean, keyRune('q')))
}

func TestCatalogLoading(t *testing.T) {
	src := testSource(t)
	loaded := []CatalogEntry{{ID: "skills/global/why", Name: "why", Group: "global"}}
	m := newTabs(TabsFlow{
		Catalog: CatalogFlow{
			Where: "me/agents@main",
			Store: "~/.loadout",
			Fetch: func() (*catalog.Source, error) { return src, nil },
			Entries: func(s *catalog.Source) ([]CatalogEntry, error) {
				if s != src {
					t.Errorf("entries for %v, want the fetched source", s)
				}
				return loaded, nil
			},
		},
		Entries: []CatalogEntry{{ID: "instructions", Name: "AGENTS.global.md", Group: "instructions", Installed: true}},
	})
	if !strings.Contains(viewText(m), "Loading the catalog from me/agents@main…") {
		t.Fatalf("view while loading:\n%s", viewText(m))
	}
	press(m, keySpace())
	if len(m.marks) != 0 {
		t.Fatal("marks allowed while loading")
	}

	msg := runBatch(t, m.Init())
	m.Update(msg)
	if m.loading || m.src != src || len(m.entries) != 1 || m.entries[0].Name != "why" {
		t.Fatalf("after load: loading = %v, entries = %+v", m.loading, m.entries)
	}
	if !strings.Contains(viewText(m), "Source: "+src.Label) {
		t.Fatalf("view after load:\n%s", viewText(m))
	}
	press(m, keySpace())
	if m.marks["skills/global/why"] != markInstall {
		t.Fatalf("marks = %v, want a download", m.marks)
	}
}

// runBatch runs the commands in a batch and returns the first message that
// is not a terminal query.
func runBatch(t *testing.T, cmd tea.Cmd) tea.Msg {
	t.Helper()
	batch, ok := cmd().(tea.BatchMsg)
	if !ok {
		t.Fatalf("Init returned %T, want a batch", cmd())
	}
	for _, c := range batch {
		if msg, ok := c().(catalogLoadedMsg); ok {
			return msg
		}
	}
	t.Fatal("no catalog load in the batch")
	return nil
}

func TestCatalogOffline(t *testing.T) {
	installed := []CatalogEntry{
		{ID: "instructions", Name: "AGENTS.global.md", Group: "instructions", Installed: true},
		{ID: "skills/global/architect", Name: "architect", Group: "global", Installed: true},
		{ID: "skills/global/why", Name: "why", Group: "global", Installed: true},
	}
	m := newTabs(TabsFlow{
		Catalog: CatalogFlow{
			Where:   "me/agents@main",
			Store:   "~/.loadout",
			Fetch:   func() (*catalog.Source, error) { return nil, errors.New("no network") },
			Entries: func(*catalog.Source) ([]CatalogEntry, error) { return installed, nil },
		},
		Entries: installed,
	})
	m.Update(runBatch(t, m.Init()))
	view := flatText(m)
	if !strings.Contains(view, "Source: me/agents@main") || !strings.Contains(view, "offline: no network; showing installed items only") {
		t.Fatalf("offline view:\n%s", viewText(m))
	}
	press(m, keySpace())
	if m.marks["instructions"] != markDelete {
		t.Fatalf("marks = %v, want a delete offline", m.marks)
	}
	press(m, keyRune('r'), keyRune('u'))
	if len(m.marks) != 0 {
		t.Fatalf("u offline marked %v", m.marks)
	}

	// Bulk keys work uniformly offline on installed items.
	press(m, keyRune('n'))
	assertMarks(t, m.marks, map[string]mark{
		"instructions":            markDelete,
		"skills/global/architect": markDelete,
		"skills/global/why":       markDelete,
	})
	press(m, keyRune('a'))
	if len(m.marks) != 0 {
		t.Fatalf("a offline did not clear deletes: %v", m.marks)
	}
	m.cursor = 1 // skills/global/architect
	press(m, keyRune('g'))
	assertMarks(t, m.marks, map[string]mark{
		"skills/global/architect": markDelete,
		"skills/global/why":       markDelete,
	})
	press(m, keyRune('g'))
	if len(m.marks) != 0 {
		t.Fatalf("second g offline did not clear group deletes: %v", m.marks)
	}
}

func TestCatalogListErrorIsReadOnly(t *testing.T) {
	src := testSource(t)
	m := newTabs(TabsFlow{
		Catalog: CatalogFlow{
			Where:   "me/agents@main",
			Fetch:   func() (*catalog.Source, error) { return src, nil },
			Entries: func(*catalog.Source) ([]CatalogEntry, error) { return nil, errors.New("bad tree") },
		},
		Entries: []CatalogEntry{{ID: "instructions", Name: "AGENTS.global.md", Group: "instructions", Installed: true}},
	})
	m.Update(runBatch(t, m.Init()))
	if !strings.Contains(flatText(m), "error: bad tree") {
		t.Fatalf("view:\n%s", viewText(m))
	}
	press(m, keySpace())
	if len(m.marks) != 0 {
		t.Fatal("marks allowed after a listing error")
	}
}

func TestCatalogEmpty(t *testing.T) {
	m := newTabs(TabsFlow{Catalog: CatalogFlow{Where: "local:/src", Store: "~/.loadout"}})
	if !strings.Contains(viewText(m), "No items in ~/.loadout.") {
		t.Fatalf("view:\n%s", viewText(m))
	}
	press(m, keySpace(), keyDown(), keyRune('u'))
}

func TestCatalogScrolls(t *testing.T) {
	m := newTestTabs(t, &tabsRecorder{}, WizardFlow{})
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 24})
	if !strings.Contains(viewText(m), "items 1-") {
		t.Fatalf("no scroll indicator:\n%s", viewText(m))
	}
	press(m, keyUp()) // wraps to the last row
	if !strings.Contains(viewText(m), "of 6") || !strings.Contains(viewText(m), "old") {
		t.Fatalf("last row not visible:\n%s", viewText(m))
	}
}

func TestTabsFitTheTerminal(t *testing.T) {
	matrix, ctx := tallMatrix(t, 30)
	// 24 rows fit the short help; the full help needs 32 on the Catalog tab.
	const width, height, fullHeight = 80, 24, 32
	for tab, titles := range map[Tab][]string{
		TabCatalog:   {"Navigate", "Select", "Actions"},
		TabHarnesses: {"Navigate", "Select", "Actions"},
		TabSettings:  {"Navigate", "Actions"},
	} {
		m := newTestTabs(t, &tabsRecorder{}, WizardFlow{Ctx: ctx, Matrix: matrix})
		m.src.Label = "local:/src" // a temp dir path is wider than the card
		m.Update(tea.WindowSizeMsg{Width: width, Height: height})
		press(m, keyRune(rune('1'+tab)))
		assertFits(t, tabNames[tab]+" short help", viewText(m), width, height)
		if tab != TabSettings {
			press(m, keySpace(), keyTab()) // a pending change blocks the switch
			assertFits(t, tabNames[tab]+" with a status line", viewText(m), width, height)
			press(m, keyRune('r'))
		}
		m.Update(tea.WindowSizeMsg{Width: width, Height: fullHeight})
		press(m, keyRune('?'))
		view := viewText(m)
		assertFits(t, tabNames[tab]+" full help", view, width, fullHeight)
		for _, title := range titles {
			if !strings.Contains(view, title) {
				t.Errorf("%s full help missing %q:\n%s", tabNames[tab], title, view)
			}
		}
	}
}

// tallMatrix is testMatrix with n skills, enough to scroll.
func tallMatrix(t *testing.T, n int) (*SkillsMatrix, harness.Context) {
	t.Helper()
	matrix, ctx := testMatrix(t)
	base := matrix.Cells[MatrixCell{Skill: "alpha", HarnessID: matrix.Harnesses[0].ID}.Key()]
	for i := len(matrix.Skills); i < n; i++ {
		skill := fmt.Sprintf("skill-%02d", i)
		matrix.Skills = append(matrix.Skills, skill)
		for _, h := range matrix.Harnesses {
			cell := base
			cell.Skill, cell.HarnessID, cell.HarnessName = skill, h.ID, h.Name
			matrix.Cells[cell.Key()] = cell
		}
	}
	return matrix, ctx
}

// assertFits fails when a view is taller or wider than the terminal.
func assertFits(t *testing.T, name, view string, width, height int) {
	t.Helper()
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	if len(lines) > height {
		t.Errorf("%s: %d lines, terminal has %d:\n%s", name, len(lines), height, view)
		return
	}
	for _, line := range lines {
		if w := cellWidth(line); w > width {
			t.Errorf("%s: a line is %d columns wide, terminal has %d:\n%s", name, w, width, view)
			return
		}
	}
}

func TestHarnessesTab(t *testing.T) {
	ctx := testContext(t)
	matrix, _ := testMatrix(t)
	flow := WizardFlow{
		Ctx:    ctx,
		Matrix: matrix,
		Review: func(selection map[string]bool) (Review, bool, error) {
			if len(selection) == 0 {
				return Review{}, false, nil
			}
			return skillsReview(nil)(selection)
		},
	}
	rec := &tabsRecorder{}
	m := newTestTabs(t, rec, flow)
	press(m, keyTab())
	view := viewText(m)
	if !strings.Contains(view, "Link your instructions and skills into each harness.") || strings.Contains(view, "v skills") {
		t.Fatalf("harness view:\n%s", view)
	}

	press(m, keySpace())
	if !m.harness.pending() {
		t.Fatal("toggle did not make a pending change")
	}
	press(m, keyRune('v'))
	if !m.harness.pending() || m.harness.step != stepMatrix {
		t.Fatal("v is no longer a key on the Harnesses tab")
	}
	press(m, keyRune('r'))
	if m.harness.pending() {
		t.Fatal("r did not reset")
	}

	press(m, keyEnter())
	if !strings.Contains(flatText(m), "No changes to review.") {
		t.Fatalf("enter without changes:\n%s", viewText(m))
	}

	press(m, keySpace(), keyEnter())
	if m.harness.step != stepReview {
		t.Fatalf("step = %v, want review", m.harness.step)
	}
	press(m, keyTab())
	if m.tab != TabHarnesses {
		t.Fatal("tab switched during a review")
	}
	calls := rec.harnessCalls
	press(m, keyEnter())
	if m.screen != screenResult || len(m.outputs) != 1 {
		t.Fatalf("screen = %v, outputs = %v", m.screen, m.outputs)
	}
	press(m, keyRune('x'))
	if rec.harnessCalls != calls+1 || m.harness.step != stepMatrix {
		t.Fatalf("reload: calls %d→%d, step = %v", calls, rec.harnessCalls, m.harness.step)
	}
}

func TestHarnessesTabStart(t *testing.T) {
	flow := TabsFlow{Harnesses: func() WizardFlow { return WizardFlow{Ctx: testContext(t)} }, Start: TabHarnesses}
	m := newTabs(flow)
	if m.tab != TabHarnesses || !strings.Contains(viewText(m), "Catalog  [Harnesses]") {
		t.Fatalf("tab = %v, want Harnesses first:\n%s", m.tab, viewText(m))
	}
}

func TestHarnessesTabBroken(t *testing.T) {
	m := newTestTabs(t, &tabsRecorder{}, WizardFlow{
		Ctx:   testContext(t),
		Error: errors.New("store manifest is broken"),
	})
	press(m, keyTab())
	view := flatText(m)
	if !strings.Contains(view, "Cannot prepare this view.") || !strings.Contains(view, "error: store manifest is broken") {
		t.Fatalf("error view:\n%s", viewText(m))
	}
	press(m, keyRune('1'))
	if m.tab != TabCatalog {
		t.Fatal("the error view blocked switching tabs")
	}
	press(m, keyRune('2'))
	assertQuits(t, press(m, keyEsc()))
}
