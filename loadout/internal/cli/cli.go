// Package cli owns argument dispatch and the top-level error and exit-code
// wrapping.
package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/charmbracelet/x/term"
	"github.com/johnnymayodev/loadout/loadout/internal/catalog"
	"github.com/johnnymayodev/loadout/loadout/internal/config"
	"github.com/johnnymayodev/loadout/loadout/internal/harness"
	"github.com/johnnymayodev/loadout/loadout/internal/plan"
	"github.com/johnnymayodev/loadout/loadout/internal/skill"
	"github.com/johnnymayodev/loadout/loadout/internal/store"
	"github.com/johnnymayodev/loadout/loadout/internal/ui"
)

// usage is printed to stdout for --help and to stderr for invalid usage.
const usage = `usage:
  loadout                          download items and link them into harnesses
  loadout --all                    same, offering every supported harness
  loadout --list [--all]           print the detected (or all) instruction targets
  loadout link                     preview and confirm linking all supported harnesses
  loadout unlink                   preview and confirm removal of managed links
  loadout sync                     re-copy stale copies and fix each managed link's form, without prompting
  loadout skills [--all]           open the Harnesses tab (non-terminal: skills table)
  loadout skills --list [--all]    print the installed skills matrix
  loadout skills link <skill>      preview and confirm linking one skill
  loadout skills unlink <skill>    preview and confirm unlinking one skill
  loadout settings --list          print how the Claude Code settings differ from the store's
  loadout settings link            preview and confirm adding the settings to ~/.claude/settings.json
  loadout settings link --replace  same, also replacing values that differ
  loadout settings unlink          preview and confirm removing the settings loadout added
  loadout catalog                  same as loadout (non-terminal: catalog --list)
  loadout catalog --list           print every item in the source and its store state
  loadout --version                print the version

options (bare loadout and catalog):
  --repo owner/name[@ref]              read items from a GitHub repository
  --source <path>                      read items from a local checkout (wins over --repo)`

// Options injects the process environment and streams. Run fills them from
// the real process; tests inject their own.
type Options struct {
	LookupEnv   harness.LookupEnv
	Cwd         string
	Stdin       io.Reader
	Stdout      io.Writer
	Stderr      io.Writer
	Interactive bool

	// TTY is the controlling terminal handed to Bubble Tea as its input.
	// Run opens and closes it when the session is interactive; RunWith leaves
	// it nil in tests, which keeps the inherited-stdin behavior. RunWith does
	// not close a caller-supplied TTY.
	TTY *os.File

	// Executable is the running binary's resolved path. When it is a
	// committed binary inside a checkout, that checkout is the source unless
	// --source or --repo is given. Run fills it; "" disables the lookup.
	Executable string

	// HTTPClient and CodeloadURL override how repository tarballs are
	// downloaded; tests point them at a local server. Nil and "" mean a
	// client with a 30-second timeout and catalog.CodeloadURL.
	HTTPClient  *http.Client
	CodeloadURL string
}

// Run executes the CLI against the process environment, standard streams, and
// terminal status, returning the process exit code.
func Run(args []string) int {
	cwd, err := os.Getwd()
	if err != nil {
		return fail(os.Stderr, err)
	}
	interactive := term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd())
	opts := Options{
		LookupEnv:   os.LookupEnv,
		Cwd:         cwd,
		Stdin:       os.Stdin,
		Stdout:      os.Stdout,
		Stderr:      os.Stderr,
		Interactive: interactive,
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, err := filepath.EvalSymlinks(exe); err == nil {
			opts.Executable = resolved
		}
	}
	if interactive {
		// Bubble Tea's cancel reader picks its macOS kqueue path when the
		// input file's name is not /dev/tty, and that path cannot interrupt a
		// read on a terminal opened by the shell as </dev/tty. Opening the
		// controlling terminal here makes it a select-based reader and removes
		// the 500 ms shutdown stall. If this fails, stdin remains a usable
		// fallback.
		if tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
			if term.IsTerminal(tty.Fd()) {
				opts.TTY = tty
				defer tty.Close()
			} else {
				tty.Close()
			}
		}
	}
	return RunWith(args, opts)
}

// RunWith executes the CLI with the given arguments and returns the process
// exit code.
func RunWith(args []string, opts Options) int {
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") {
		fmt.Fprintln(opts.Stdout, usage)
		return 0
	}
	// Version reporting needs neither HOME nor a working directory.
	if len(args) == 1 && (args[0] == "--version" || args[0] == "-v") {
		printVersion(opts.Stdout)
		return 0
	}

	args, flags, err := extractSourceFlags(args)
	if err != nil {
		fmt.Fprintf(opts.Stderr, "error: %v\n", err)
		fmt.Fprintln(opts.Stderr, usage)
		return 2
	}
	if flags.any() && !acceptsSourceFlags(args) {
		fmt.Fprintln(opts.Stderr, usage)
		return 2
	}
	if !flags.any() {
		if root, ok := checkoutOf(opts.Executable); ok {
			flags = sourceFlags{source: root, hasSource: true, fromCheckout: true}
		}
	}

	home, err := harness.ResolveHome(opts.LookupEnv)
	if err != nil {
		return fail(opts.Stderr, err)
	}
	cfg, err := config.Load(config.Path(harness.ConfigHome(opts.LookupEnv, home)))
	if err != nil {
		return fail(opts.Stderr, err)
	}
	ctx, err := buildContext(opts, cfg, cfg.Store)
	if err != nil {
		return fail(opts.Stderr, err)
	}

	prompt := ui.Prompter{
		In:          bufio.NewReader(opts.Stdin),
		Out:         opts.Stdout,
		Err:         opts.Stderr,
		Interactive: opts.Interactive,
	}
	// A nil *os.File in an io.Reader is not a nil reader: Bubble Tea would read
	// from it and fail. Windows has no /dev/tty, so TTY is nil there.
	if opts.TTY != nil {
		prompt.TTY = opts.TTY
	}

	var runErr error
	switch {
	case len(args) == 0 || (len(args) == 1 && args[0] == "--all"):
		runErr = launchFlow(ctx, prompt, len(args) == 1 && args[0] == "--all", opts, cfg, flags)
	case args[0] == "--list" && (len(args) == 1 || (len(args) == 2 && args[1] == "--all")):
		runErr = listFlow(ctx, prompt, len(args) == 2)
	case len(args) == 1 && args[0] == "link":
		runErr = linkFlow(ctx, prompt)
	case len(args) == 1 && args[0] == "unlink":
		runErr = unlinkFlow(ctx, prompt)
	case len(args) == 1 && args[0] == "sync":
		runErr = syncFlow(ctx, prompt)
	case len(args) == 1 && args[0] == "catalog" && prompt.Interactive:
		runErr = launchFlowTUI(ctx, prompt, false, opts, cfg, flags, ui.TabCatalog)
	case args[0] == "catalog" && (len(args) == 1 || (len(args) == 2 && args[1] == "--list")):
		runErr = catalogListFlow(ctx, prompt, opts, cfg, flags)
	case args[0] == "skills":
		inv, ok := parseSkillsInvocation(args[1:])
		if !ok {
			fmt.Fprintln(opts.Stderr, usage)
			return 2
		}
		if inv.mode == skillsModeHelp {
			fmt.Fprintln(opts.Stdout, usage)
			return 0
		}
		runErr = skillsFlowDispatch(ctx, prompt, inv, opts, cfg)
	case args[0] == "settings":
		mode, ok := parseSettingsInvocation(args[1:])
		if !ok {
			fmt.Fprintln(opts.Stderr, usage)
			return 2
		}
		if mode == settingsModeHelp {
			fmt.Fprintln(opts.Stdout, usage)
			return 0
		}
		runErr = settingsCommand(ctx, prompt, mode)
	default:
		fmt.Fprintln(opts.Stderr, usage)
		return 2
	}
	if errors.Is(runErr, errReported) {
		return 1
	}
	if runErr != nil {
		return fail(opts.Stderr, runErr)
	}
	return 0
}

// buildContext builds the harness context for storeDir and applies the
// per-harness copy overrides from cfg.
func buildContext(opts Options, cfg config.Config, storeDir string) (harness.Context, error) {
	ctx, err := harness.BuildContext(opts.LookupEnv, opts.Cwd, storeDir)
	if err != nil {
		return harness.Context{}, err
	}
	return ctx.WithCopy(cfg.Copy)
}

// skillsMode identifies the flow one parsed "skills" invocation selects.
type skillsMode int

const (
	skillsModeManage skillsMode = iota
	skillsModeList
	skillsModeLink
	skillsModeUnlink
	skillsModeHelp
)

// skillsInvocation is one parsed "skills" command line.
type skillsInvocation struct {
	mode    skillsMode
	showAll bool
	name    string
}

// parseSkillsInvocation parses the arguments after "skills" once, so the
// dispatch never reinterprets them. It owns every flag: -h/--help in the
// command position selects help, --all widens a manage or list invocation, and
// a flag where a skill name belongs is invalid usage. Only "--" before the name
// lets the name begin with "-". skill.ValidateName remains authoritative for
// the name itself.
func parseSkillsInvocation(args []string) (skillsInvocation, bool) {
	if len(args) == 0 {
		return skillsInvocation{mode: skillsModeManage}, true
	}
	switch args[0] {
	case "-h", "--help":
		if len(args) == 1 {
			return skillsInvocation{mode: skillsModeHelp}, true
		}
	case "--all":
		if len(args) == 1 {
			return skillsInvocation{mode: skillsModeManage, showAll: true}, true
		}
	case "--list":
		inv := skillsInvocation{mode: skillsModeList}
		rest := args[1:]
		if len(rest) > 0 && rest[0] == "--all" {
			inv.showAll = true
			rest = rest[1:]
		}
		if len(rest) == 0 {
			return inv, true
		}
	case "link", "unlink":
		inv := skillsInvocation{mode: skillsModeLink}
		if args[0] == "unlink" {
			inv.mode = skillsModeUnlink
		}
		rest := args[1:]
		terminated := false
		if len(rest) > 0 && rest[0] == "--" {
			terminated = true
			rest = rest[1:]
		}
		if len(rest) != 1 {
			return skillsInvocation{}, false
		}
		if !terminated && strings.HasPrefix(rest[0], "-") {
			return skillsInvocation{}, false
		}
		inv.name = rest[0]
		return inv, true
	}
	return skillsInvocation{}, false
}

func fail(stderr io.Writer, err error) int {
	fmt.Fprintf(stderr, "error: %v\n", err)
	return 1
}

// launchFlow opens the tabs in a terminal and otherwise offers the
// instruction and skills modes as line prompts.
func launchFlow(ctx harness.Context, p ui.Prompter, showAll bool, opts Options, cfg config.Config, flags sourceFlags) error {
	if p.Interactive {
		return launchFlowTUI(ctx, p, showAll, opts, cfg, flags, ui.TabCatalog)
	}
	return launchFlowPlain(ctx, p, showAll)
}

func launchFlowPlain(ctx harness.Context, p ui.Prompter, showAll bool) error {
	fmt.Fprintln(p.Out, "What do you want to manage?")
	for {
		choice, ok := p.Ask("Choose: [1] instructions (AGENTS.global.md)  [2] skills  [q] cancel: ")
		if !ok {
			fmt.Fprintln(p.Out, "Cancelled. No changes made.")
			return nil
		}
		switch strings.ToLower(strings.TrimSpace(choice)) {
		case "q":
			fmt.Fprintln(p.Out, "Cancelled. No changes made.")
			return nil
		case "1":
			return pickerFlowPlain(ctx, p, showAll)
		case "2":
			return skillsFlow(ctx, p, showAll)
		default:
			fmt.Fprintln(p.Out, `Enter "1" to manage instructions, "2" to manage skills, or "q" to cancel.`)
		}
	}
}

// launchFlowTUI runs the Catalog, Harnesses, and Settings tabs, starting on
// start. A local source opens before the program starts; a repository
// downloads in the background. A bad source is an error before the program
// starts.
func launchFlowTUI(ctx harness.Context, p ui.Prompter, showAll bool, opts Options, cfg config.Config, flags sourceFlags, start ui.Tab) error {
	state := &tuiState{
		ctx:        ctx,
		cfg:        cfg,
		configPath: config.Path(harness.ConfigHome(opts.LookupEnv, ctx.Home)),
		opts:       opts,
		flags:      flags,
		showAll:    showAll,
	}
	catalogFlow := ui.CatalogFlow{
		Store: harness.DisplayPath(ctx.Store, ctx.Home),
		Entries: func(src *catalog.Source) ([]ui.CatalogEntry, error) {
			return catalogEntries(state.ctx, src)
		},
		Review: func(src *catalog.Source, req ui.CatalogRequest) (ui.Review, bool, error) {
			return storeReview(state.ctx)(src, req)
		},
	}
	if flags.hasSource {
		src, err := localSource(opts, flags.source)
		if err != nil {
			return err
		}
		catalogFlow.Source = src
		catalogFlow.Where = src.Label
	} else {
		repo, err := sourceRepo(cfg, flags)
		if err != nil {
			return err
		}
		catalogFlow.Where = repo.String()
		catalogFlow.Fetch = func() (*catalog.Source, error) {
			repo, err := sourceRepo(state.cfg, flags)
			if err != nil {
				return nil, err
			}
			src, err := fetchRepo(opts, repo)
			var offline offlineError
			if errors.As(err, &offline) {
				return nil, offline.err
			}
			return src, err
		}
	}
	entries, err := catalogEntries(ctx, catalogFlow.Source)
	if err != nil {
		return err
	}

	result, err := ui.RunTabs(ui.TabsFlow{
		Catalog: catalogFlow,
		Entries: entries,
		Harnesses: func() ui.WizardFlow {
			return harnessesFlow(state.ctx, showAll)
		},
		Settings: state.settingsFlow,
		Start:    start,
	}, p.TTY)
	if err != nil {
		return err
	}
	if len(result.Outputs) == 0 {
		fmt.Fprintln(p.Out, "No changes made.")
	}
	for i, output := range result.Outputs {
		if i > 0 {
			fmt.Fprintln(p.Out)
		}
		if output != "" {
			fmt.Fprintln(p.Out, output)
		}
	}
	if result.Failed {
		return errReported
	}
	return nil
}

// storeReview builds the review for the Catalog tab's marks.
func storeReview(ctx harness.Context) func(*catalog.Source, ui.CatalogRequest) (ui.Review, bool, error) {
	return func(src *catalog.Source, req ui.CatalogRequest) (ui.Review, bool, error) {
		storePlan, err := plan.Store(ctx, src, plan.StoreRequest(req))
		if err != nil {
			return ui.Review{}, false, err
		}
		return ui.Review{
			Text: plan.RenderStorePlan(storePlan, ctx),
			Apply: func(stdout, stderr io.Writer) error {
				return plan.ApplyStore(storePlan, ctx, stdout, stderr)
			},
		}, true, nil
	}
}

// harnessesFlow prepares the Harnesses tab: one matrix over the installed
// items. A failure shows in the tab instead of the matrix.
func harnessesFlow(ctx harness.Context, showAll bool) ui.WizardFlow {
	flow := ui.WizardFlow{Ctx: ctx}
	installed, err := store.LoadInstalled(ctx.Store)
	if err == nil {
		var visible []harness.Harness
		visible, err = harness.VisibleSkills(ctx, showAll)
		if err == nil {
			var matrix ui.SkillsMatrix
			matrix, err = buildSkillsMatrix(ctx, installed.Instructions, installed.Skills, visible)
			if err == nil && installed.Settings {
				err = addSettingsRow(ctx, &matrix)
			}
			flow.Matrix = &matrix
			flow.Review = matrixReview(matrix, ctx)
		}
	}
	flow.InstructionsMissing = !installed.Instructions
	flow.Error = err
	return flow
}

// errInstructionsMissing is the error for instruction commands when the
// instructions are not installed.
var errInstructionsMissing = errors.New("AGENTS.global.md is not in the store; download it with loadout catalog")

// requireInstructions fails unless the manifest lists the instructions.
func requireInstructions(ctx harness.Context, missing error) error {
	installed, err := store.LoadInstalled(ctx.Store)
	if err != nil {
		return err
	}
	if !installed.Instructions {
		return missing
	}
	return nil
}

// pickerFlowPlain prints the table and the non-interactive notice; choosing
// harnesses needs a terminal.
func pickerFlowPlain(ctx harness.Context, p ui.Prompter, showAll bool) error {
	if err := requireInstructions(ctx, errInstructionsMissing); err != nil {
		return err
	}

	visible, err := harness.Visible(ctx, showAll)
	if err != nil {
		return err
	}
	current, err := managedSelection(visible, ctx)
	if err != nil {
		return err
	}
	table, err := ui.RenderTable(visible, ctx, current, -1)
	if err != nil {
		return err
	}
	fmt.Fprintln(p.Out, table)
	fmt.Fprintln(p.Out, "Interactive selection needs a terminal; no changes made.")
	fmt.Fprintln(p.Out, "Cancelled. No changes made.")
	return nil
}

// listFlow prints the detected (or all) harnesses as a table.
func listFlow(ctx harness.Context, p ui.Prompter, showAll bool) error {
	harnesses, err := harness.Visible(ctx, showAll)
	if err != nil {
		return err
	}
	selected, err := managedSelection(harnesses, ctx)
	if err != nil {
		return err
	}
	table, err := ui.RenderTable(harnesses, ctx, selected, -1)
	if err != nil {
		return err
	}
	fmt.Fprintln(p.Out, table)
	if len(harnesses) == 0 {
		fmt.Fprintln(p.Out, "No supported harnesses were detected. Use `loadout --all` to show every supported target.")
	}
	return nil
}

// linkFlow links the installed instructions into every supported harness.
func linkFlow(ctx harness.Context, p ui.Prompter) error {
	if err := requireInstructions(ctx, errInstructionsMissing); err != nil {
		return err
	}
	targets := harness.WithInstructions(ctx.Harnesses)
	linkPlan, err := plan.Links(targets, ctx)
	if err != nil {
		return err
	}
	notes, err := plan.LinkNotes(targets, ctx)
	if err != nil {
		return err
	}
	planText := plan.RenderLinkPlan(linkPlan, ctx)
	if len(linkPlan.ToCreate) == 0 && len(linkPlan.ToSync) == 0 {
		fmt.Fprintln(p.Out, planText)
		fmt.Fprintln(p.Out, "No changes made.")
		printLinkNotes(notes, p.Err)
		return nil
	}

	question, done := createPrompts(len(linkPlan.ToCreate), len(linkPlan.ToSync), anyCopy(linkPlan.ToCreate, harnessCopies))
	confirmed, err := p.Confirm(planText, question, done, "")
	if err != nil {
		return err
	}
	if !confirmed {
		return nil
	}
	if err := plan.ApplyReconcile(plan.ReconcilePlan{LinkPlan: linkPlan}, ctx, p.Out, p.Err); err != nil {
		return err
	}
	printLinkNotes(notes, p.Err)
	return nil
}

// unlinkFlow removes managed links; removal needs interactive confirmation.
func unlinkFlow(ctx harness.Context, p ui.Prompter) error {
	if err := requireInstructions(ctx, errors.New("AGENTS.global.md is not installed; no changes made")); err != nil {
		return err
	}
	unlinkPlan, err := plan.Unlinks(harness.WithInstructions(ctx.Harnesses), ctx)
	if err != nil {
		return err
	}
	planText := plan.RenderUnlinkPlan(unlinkPlan, ctx)
	if len(unlinkPlan.ToRemove) == 0 {
		fmt.Fprintln(p.Out, planText)
		fmt.Fprintln(p.Out, "No changes made.")
		return nil
	}

	question, done := removePrompts(len(unlinkPlan.ToRemove), anyCopy(unlinkPlan.ToRemove, harnessCopies))
	confirmed, err := p.Confirm(planText, question, done, "removal requires interactive confirmation; no changes made")
	if err != nil {
		return err
	}
	if !confirmed {
		return nil
	}
	return plan.RemoveManagedLinks(unlinkPlan.ToRemove, ctx, p.Out, p.Err)
}

// syncFlow syncs every stale managed destination without prompting: it only
// replaces managed symlinks and recorded copies, with the store as the source
// of truth, and merges missing or outdated settings where they are linked. A
// settings file that cannot be merged into does not stop the rest.
func syncFlow(ctx harness.Context, p ui.Prompter) error {
	syncPlan, err := plan.Sync(ctx)
	if err != nil {
		return err
	}
	settingsPlans, settingsErr := plan.SettingsSync(ctx)
	fmt.Fprintln(p.Out, plan.RenderSyncPlan(syncPlan, ctx))
	for _, settingsPlan := range settingsPlans {
		fmt.Fprintln(p.Out, plan.RenderSettingsPlan(settingsPlan, ctx))
	}
	if syncPlan.Empty() && len(settingsPlans) == 0 {
		fmt.Fprintln(p.Out, "No changes made.")
		return settingsErr
	}
	if !syncPlan.Empty() {
		if err := plan.ApplySync(syncPlan, ctx, p.Out, p.Err); err != nil {
			return errors.Join(err, settingsErr)
		}
	}
	return errors.Join(settingsErr, applySettingsPlans(settingsPlans, ctx, p.Out))
}

// createPrompts returns the confirmation question and acknowledgement for
// creating and syncing entries. Plans that only create symlinks keep the
// symlink wording.
func createPrompts(create, sync int, copies bool) (question, done string) {
	if sync == 0 && !copies {
		return fmt.Sprintf(`Type "yes" to create the %d symlink(s) listed above: `, create),
			fmt.Sprintf("Confirmation received; creating %d symlink(s).", create)
	}
	n := create + sync
	return fmt.Sprintf(`Type "yes" to make the %d change(s) listed above: `, n),
		fmt.Sprintf("Confirmation received; making %d change(s).", n)
}

// removePrompts returns the confirmation question and acknowledgement for
// removing managed entries.
func removePrompts(n int, copies bool) (question, done string) {
	noun := "managed symlink(s)"
	if copies {
		noun = "managed symlink(s) and copies"
	}
	return fmt.Sprintf(`Type "yes" to remove the %d %s listed above: `, n, noun),
		fmt.Sprintf("Confirmation received; removing %d %s.", n, noun)
}

func anyCopy[T any](items []T, copies func(T) bool) bool {
	return slices.ContainsFunc(items, copies)
}

func harnessCopies(h harness.Harness) bool { return h.Copy }

func cellCopies(c plan.SkillCell) bool { return c.Copy }

// matrixReview builds the review for a Harnesses tab selection: the
// instructions row becomes an instructions plan, the skill rows a skills
// plan, and the settings row a settings plan, applied in that order. The plans the review shows are exactly the
// plans that run.
func matrixReview(matrix ui.SkillsMatrix, ctx harness.Context) func(map[string]bool) (ui.Review, bool, error) {
	return func(selected map[string]bool) (ui.Review, bool, error) {
		var targets, chosen []harness.Harness
		chosenIDs := make(map[string]bool)
		if hasRow(matrix, ui.InstructionsRow) {
			for _, h := range harness.WithInstructions(matrix.Harnesses) {
				targets = append(targets, h)
				if selected[skill.CellKey(ui.InstructionsRow, h.ID)] {
					chosen = append(chosen, h)
					chosenIDs[h.ID] = true
				}
			}
		}
		reconcilePlan, err := plan.Reconcile(targets, chosenIDs, ctx)
		if err != nil {
			return ui.Review{}, false, err
		}
		skillsPlan, err := plan.SkillReconcile(matrixPlanCells(matrix), selected, ctx.Store)
		if err != nil {
			return ui.Review{}, false, err
		}
		instructionsChange := len(reconcilePlan.ToCreate) > 0 || len(reconcilePlan.ToSync) > 0 || len(reconcilePlan.ToRemove) > 0
		skillsChange := len(skillsPlan.ToCreate) > 0 || len(skillsPlan.ToSync) > 0 || len(skillsPlan.ToRemove) > 0
		settingsPlans, err := matrixSettingsPlans(matrix, selected, ctx)
		if err != nil {
			return ui.Review{}, false, err
		}
		if !instructionsChange && !skillsChange && len(settingsPlans) == 0 {
			return ui.Review{}, false, nil
		}
		notes, err := plan.LinkNotes(chosen, ctx)
		if err != nil {
			return ui.Review{}, false, err
		}

		var sections []string
		if instructionsChange {
			sections = append(sections, retitle(plan.RenderReconcilePlan(reconcilePlan, ctx), "Instructions plan:"))
		}
		if skillsChange {
			sections = append(sections, retitle(plan.RenderSkillsReconcilePlan(skillsPlan, ctx), "Skills plan:"))
		}
		for _, p := range settingsPlans {
			sections = append(sections, plan.RenderSettingsPlan(p, ctx))
		}
		return ui.Review{
			Text: strings.Join(sections, "\n\n"),
			Apply: func(stdout, stderr io.Writer) error {
				if instructionsChange {
					if err := plan.ApplyReconcile(reconcilePlan, ctx, stdout, stderr); err != nil {
						return err
					}
				}
				if skillsChange {
					if err := plan.ApplySkills(skillsPlan, ctx, stdout, stderr); err != nil {
						return err
					}
				}
				if err := applySettingsPlans(settingsPlans, ctx, stdout); err != nil {
					return err
				}
				printLinkNotes(notes, stderr)
				return nil
			},
		}, true, nil
	}
}

// hasRow reports whether the matrix has the given row.
func hasRow(matrix ui.SkillsMatrix, row string) bool {
	for _, r := range matrix.Skills {
		if r == row {
			return true
		}
	}
	return false
}

// retitle replaces a rendered plan's first line.
func retitle(text, title string) string {
	_, rest, _ := strings.Cut(text, "\n")
	return title + "\n" + rest
}

// skillsFlowDispatch runs the parsed skills invocation.
func skillsFlowDispatch(ctx harness.Context, p ui.Prompter, inv skillsInvocation, opts Options, cfg config.Config) error {
	switch inv.mode {
	case skillsModeManage:
		if p.Interactive {
			return launchFlowTUI(ctx, p, inv.showAll, opts, cfg, sourceFlags{}, ui.TabHarnesses)
		}
		return skillsFlow(ctx, p, inv.showAll)
	case skillsModeList:
		return skillsListFlow(ctx, p, inv.showAll)
	case skillsModeLink:
		return skillsLinkFlow(ctx, p, inv.name)
	case skillsModeUnlink:
		return skillsUnlinkFlow(ctx, p, inv.name)
	}
	return nil
}

// skillsFlow prints the read-only skills matrix and the notice that
// selection needs a terminal.
func skillsFlow(ctx harness.Context, p ui.Prompter, showAll bool) error {
	matrix, ok, err := loadSkillsMatrix(ctx, showAll)
	if err != nil {
		return err
	}
	if !ok {
		printNoSkills(ctx, p.Out)
		return nil
	}
	if err := printSkillsMatrix(p.Out, matrix, ctx); err != nil {
		return err
	}
	fmt.Fprintln(p.Out, "Interactive selection needs a terminal; no changes made.")
	fmt.Fprintln(p.Out, "Cancelled. No changes made.")
	return nil
}

// skillsListFlow prints the read-only skills matrix.
func skillsListFlow(ctx harness.Context, p ui.Prompter, showAll bool) error {
	matrix, ok, err := loadSkillsMatrix(ctx, showAll)
	if err != nil {
		return err
	}
	if !ok {
		printNoSkills(ctx, p.Out)
		return nil
	}
	return printSkillsMatrix(p.Out, matrix, ctx)
}

// loadSkillsMatrix builds the matrix of installed skills over the visible
// harnesses. ok is false when no skills are installed; the caller owns the
// empty-state guidance.
func loadSkillsMatrix(ctx harness.Context, showAll bool) (ui.SkillsMatrix, bool, error) {
	installed, err := store.LoadInstalled(ctx.Store)
	if err != nil {
		return ui.SkillsMatrix{}, false, err
	}
	if len(installed.Skills) == 0 {
		return ui.SkillsMatrix{}, false, nil
	}
	visible, err := harness.VisibleSkills(ctx, showAll)
	if err != nil {
		return ui.SkillsMatrix{}, false, err
	}
	matrix, err := buildSkillsMatrix(ctx, false, installed.Skills, visible)
	if err != nil {
		return ui.SkillsMatrix{}, false, err
	}
	return matrix, true, nil
}

// printSkillsMatrix writes the table and, when no harness is visible, the hint
// that names the flag widening the selection.
func printSkillsMatrix(out io.Writer, matrix ui.SkillsMatrix, ctx harness.Context) error {
	table, err := ui.RenderSkillsTable(matrix, ctx, managedSkillSelection(matrix))
	if err != nil {
		return err
	}
	fmt.Fprintln(out, table)
	if len(matrix.Harnesses) == 0 {
		fmt.Fprintln(out, "No supported harnesses were detected. Use `loadout skills --all` to show every supported target.")
	}
	return nil
}

// installedSkill validates name and loads the installed items. found
// reports whether a skill with that name is installed.
func installedSkill(ctx harness.Context, name string) (s skill.Skill, installed store.Installed, found bool, err error) {
	if err := skill.ValidateName(name); err != nil {
		return skill.Skill{}, store.Installed{}, false, err
	}
	installed, err = store.LoadInstalled(ctx.Store)
	if err != nil {
		return skill.Skill{}, store.Installed{}, false, err
	}
	for _, s := range installed.Skills {
		if s.Name == name {
			return s, installed, true, nil
		}
	}
	return skill.Skill{}, installed, false, nil
}

// skillsLinkFlow links one installed skill, and the skills it requires, into
// every supported harness.
func skillsLinkFlow(ctx harness.Context, p ui.Prompter, name string) error {
	s, installed, found, err := installedSkill(ctx, name)
	if err != nil {
		return err
	}
	if len(installed.Skills) == 0 {
		printNoSkills(ctx, p.Out)
		return nil
	}
	if !found {
		return fmt.Errorf("skill not installed: %s", name)
	}
	skills, err := withRequired(s, installed.Skills)
	if err != nil {
		return err
	}
	cells := skillCells(skills, ctx.Harnesses, true)
	skillsPlan, err := plan.SkillLinks(cells, ctx.Store)
	if err != nil {
		return err
	}
	planText := plan.RenderSkillLinkPlan(skillsPlan, ctx)
	if len(skillsPlan.ToCreate) == 0 && len(skillsPlan.ToSync) == 0 {
		fmt.Fprintln(p.Out, planText)
		fmt.Fprintln(p.Out, "No changes made.")
		return nil
	}

	question, done := createPrompts(len(skillsPlan.ToCreate), len(skillsPlan.ToSync), anyCopy(skillsPlan.ToCreate, cellCopies))
	confirmed, err := p.Confirm(planText, question, done, "")
	if err != nil {
		return err
	}
	if !confirmed {
		return nil
	}
	return plan.ApplySkills(plan.SkillsPlan{ToCreate: skillsPlan.ToCreate, ToSync: skillsPlan.ToSync}, ctx, p.Out, p.Err)
}

// skillsUnlinkFlow removes one installed skill's managed links. Reserved
// names can still be cleaned up. It refuses while a skill that requires it is
// linked in one of the harnesses.
func skillsUnlinkFlow(ctx harness.Context, p ui.Prompter, name string) error {
	s, installed, found, err := installedSkill(ctx, name)
	if err != nil {
		return err
	}
	if !found {
		return fmt.Errorf("skill not installed: %s", name)
	}
	if err := checkNoLinkedDependents(ctx, name, installed.Skills); err != nil {
		return err
	}
	cells := skillCells([]skill.Skill{s}, ctx.Harnesses, false)
	skillsPlan, err := plan.SkillUnlinks(cells, ctx.Store)
	if err != nil {
		return err
	}
	planText := plan.RenderSkillUnlinkPlan(skillsPlan, ctx)
	if len(skillsPlan.ToRemove) == 0 {
		fmt.Fprintln(p.Out, planText)
		fmt.Fprintln(p.Out, "No changes made.")
		return nil
	}

	question, done := removePrompts(len(skillsPlan.ToRemove), anyCopy(skillsPlan.ToRemove, cellCopies))
	confirmed, err := p.Confirm(planText, question, done, "removal requires interactive confirmation; no changes made")
	if err != nil {
		return err
	}
	if !confirmed {
		return nil
	}
	return plan.RemoveManagedSkillLinks(skillsPlan.ToRemove, ctx, p.Out, p.Err)
}

// withRequired returns s and every installed skill it requires, directly or
// through other required skills. A required skill that is not installed is
// an error.
func withRequired(s skill.Skill, installed []skill.Skill) ([]skill.Skill, error) {
	byName := make(map[string]skill.Skill, len(installed))
	for _, other := range installed {
		byName[other.Name] = other
	}
	requires := skill.LoadRequires(installed)
	var skills, missing []string
	for _, name := range requires.Closure([]string{s.Name}) {
		if _, ok := byName[name]; ok {
			skills = append(skills, name)
		} else {
			missing = append(missing, name)
		}
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("%s requires %s, which is not installed; download it in the Catalog first", s.Name, strings.Join(missing, ", "))
	}
	out := make([]skill.Skill, 0, len(skills))
	for _, name := range skills {
		out = append(out, byName[name])
	}
	return out, nil
}

// checkNoLinkedDependents fails when an installed skill that requires name
// has a managed link in one of the harnesses.
func checkNoLinkedDependents(ctx harness.Context, name string, installed []skill.Skill) error {
	ledger, err := plan.LoadLedger(ctx.Store)
	if err != nil {
		return err
	}
	requires := skill.LoadRequires(installed)
	var linked []string
	for _, other := range installed {
		if !slices.Contains(requires[other.Name], name) {
			continue
		}
		for _, h := range ctx.Harnesses {
			status, err := ledger.Status(filepath.Join(h.SkillsDir, other.Name), other.SourceDir, h.Copy)
			if err != nil {
				return err
			}
			if status.State == harness.Managed {
				linked = append(linked, fmt.Sprintf("%s (in %s)", other.Name, h.Name))
			}
		}
	}
	if len(linked) > 0 {
		return fmt.Errorf("%s is required by %s; unlink those first", name, strings.Join(linked, ", "))
	}
	return nil
}

// buildSkillsMatrix classifies every item/harness cell and selects the
// destinations that are already managed. With instructions set, the first
// row is the instructions; a harness without an instructions target shows
// that cell as unavailable.
func buildSkillsMatrix(ctx harness.Context, instructions bool, skills []skill.Skill, harnesses []harness.Harness) (ui.SkillsMatrix, error) {
	ledger, err := plan.LoadLedger(ctx.Store)
	if err != nil {
		return ui.SkillsMatrix{}, err
	}
	matrix := ui.SkillsMatrix{
		Skills:    make([]string, 0, len(skills)+1),
		Harnesses: harnesses,
		Cells:     make(map[string]ui.MatrixCell),
		Initial:   make(map[string]bool),
		Requires:  skill.LoadRequires(skills),
	}
	if instructions {
		matrix.Skills = append(matrix.Skills, ui.InstructionsRow)
		for _, h := range harnesses {
			cell := ui.MatrixCell{
				Skill:       ui.InstructionsRow,
				HarnessID:   h.ID,
				HarnessName: h.Name,
				Source:      ctx.SourceFile,
				Target:      h.Target,
				State:       harness.Absent,
				Copy:        h.Copy,
			}
			if h.HasInstructions() {
				status, err := ledger.Status(h.Target, ctx.SourceFile, h.Copy)
				if err != nil {
					return ui.SkillsMatrix{}, err
				}
				cell.State, cell.Stale = status.State, status.Stale
			} else {
				cell.Unavailable = h.Name + " has no global instructions file."
			}
			matrix.Cells[cell.Key()] = cell
			if cell.State == harness.Managed {
				matrix.Initial[cell.Key()] = true
			}
		}
	}
	for _, s := range skills {
		matrix.Skills = append(matrix.Skills, s.Name)
		for _, h := range harnesses {
			target := filepath.Join(h.SkillsDir, s.Name)
			status, err := ledger.Status(target, s.SourceDir, h.Copy)
			if err != nil {
				return ui.SkillsMatrix{}, err
			}
			cell := ui.MatrixCell{
				Skill:       s.Name,
				HarnessID:   h.ID,
				HarnessName: h.Name,
				Source:      s.SourceDir,
				Target:      target,
				State:       status.State,
				Stale:       status.Stale,
				Copy:        h.Copy,
				Unavailable: harness.SkillUnavailableReason(h, s.Name),
			}
			matrix.Cells[cell.Key()] = cell
			if status.State == harness.Managed {
				matrix.Initial[cell.Key()] = true
			}
		}
	}
	return matrix, nil
}

// managedSkillSelection collects cells whose destination is already a managed
// link.
func managedSkillSelection(matrix ui.SkillsMatrix) map[string]bool {
	selected := make(map[string]bool)
	for key, cell := range matrix.Cells {
		if cell.State == harness.Managed {
			selected[key] = true
		}
	}
	return selected
}

// matrixPlanCells converts a matrix's skill rows into plan cells in stable
// row-major order.
func matrixPlanCells(matrix ui.SkillsMatrix) []plan.SkillCell {
	cells := make([]plan.SkillCell, 0, len(matrix.Cells))
	for _, skillName := range matrix.Skills {
		if !ui.IsSkillRow(skillName) {
			continue
		}
		for _, h := range matrix.Harnesses {
			cell, ok := matrix.Cell(skillName, h.ID)
			if !ok {
				continue
			}
			cells = append(cells, plan.SkillCell{
				Skill:       cell.Skill,
				HarnessID:   cell.HarnessID,
				HarnessName: cell.HarnessName,
				Source:      cell.Source,
				Target:      cell.Target,
				Unavailable: cell.Unavailable,
				Copy:        cell.Copy,
			})
		}
	}
	return cells
}

// skillCells builds plan cells for one or more skills across harnesses.
func skillCells(skills []skill.Skill, harnesses []harness.Harness, withAvailability bool) []plan.SkillCell {
	cells := make([]plan.SkillCell, 0, len(skills)*len(harnesses))
	for _, s := range skills {
		for _, h := range harnesses {
			cell := plan.SkillCell{
				Skill:       s.Name,
				HarnessID:   h.ID,
				HarnessName: h.Name,
				Source:      s.SourceDir,
				Target:      filepath.Join(h.SkillsDir, s.Name),
				Copy:        h.Copy,
			}
			if withAvailability {
				cell.Unavailable = harness.SkillUnavailableReason(h, s.Name)
			}
			cells = append(cells, cell)
		}
	}
	return cells
}

func printNoSkills(ctx harness.Context, out io.Writer) {
	fmt.Fprintf(out, "No skills installed in %s.\n", harness.DisplayPath(ctx.Store, ctx.Home))
	fmt.Fprintln(out, "Download skills with loadout catalog.")
	fmt.Fprintln(out, "No changes made.")
}

// managedSelection collects the IDs whose target is already a managed link.
func managedSelection(harnesses []harness.Harness, ctx harness.Context) (map[string]bool, error) {
	ledger, err := plan.LoadLedger(ctx.Store)
	if err != nil {
		return nil, err
	}
	selected := make(map[string]bool)
	for _, h := range harnesses {
		status, err := ledger.Status(h.Target, ctx.SourceFile, h.Copy)
		if err != nil {
			return nil, err
		}
		if status.State == harness.Managed {
			selected[h.ID] = true
		}
	}
	return selected, nil
}

func printLinkNotes(notes string, stderr io.Writer) {
	if notes != "" {
		fmt.Fprintln(stderr, notes)
	}
}
