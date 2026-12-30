// Package harness resolves the supported AI coding harnesses and their
// global instructions and skills targets from the process environment.
package harness

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
)

// SourceDirName is the default store: the directory under the user's home
// directory that holds the shared instructions file and skills every harness
// links to. It is deliberately outside every harness directory and outside the
// XDG config home. The config file can point the store somewhere else.
const SourceDirName = ".loadout"

// SourceFileName is the shared instructions file inside SourceDirName. It is
// not named AGENTS.md so that agents working in a checkout of the source
// repository do not load the global instructions as project instructions.
const SourceFileName = "AGENTS.global.md"

// SettingsFileName is the file of Claude Code settings to merge, relative to
// SourceDirName. It is merged into the harness's own settings file, never
// linked, because the user and the harness write to that file too.
const SettingsFileName = "settings/claude.json"

// Harness is one supported AI coding harness and where it reads its global
// instructions and skills from.
type Harness struct {
	ID        string
	Name      string
	Target    string
	SkillsDir string
	// Settings is the harness's own settings file, which SettingsFileName is
	// merged into, or "" when loadout has no settings for the harness.
	Settings    string
	Executables []string
	InstallDirs []string
	// Copy is true when the harness receives copies of the store's items
	// instead of symlinks into the store. It starts at the harness's default,
	// which is always true on Windows, and the config can override it (see
	// Context.WithCopy).
	Copy bool
}

// Context is the resolved environment shared by every command: the home
// directory, the store and its instructions file, the Codex home (needed for the AGENTS.override.md note) and every supported
// harness.
type Context struct {
	Home       string
	Store      string
	SourceFile string
	CodexHome  string
	Harnesses  []Harness

	path string // PATH captured when the context was built
	cwd  string // working directory captured when the context was built
}

// State is how the filesystem entry at a harness target relates to the
// canonical shared instructions file.
type State string

const (
	// Managed marks a symlink pointing at the canonical instructions file.
	Managed State = "managed"
	// Symlink marks a symlink pointing anywhere else.
	Symlink State = "symlink"
	// Path marks a regular file or directory.
	Path State = "path"
	// Absent marks a missing entry.
	Absent State = "absent"
)

// LookupEnv mirrors os.LookupEnv: it reports the value of an environment
// variable and whether the variable is present at all.
type LookupEnv func(key string) (string, bool)

// ResolveHome returns HOME from the environment lookup. It must be set to an
// absolute path. Windows shells usually leave HOME unset, so there USERPROFILE
// stands in for a HOME that is unset or not a Windows path.
func ResolveHome(lookup LookupEnv) (string, error) {
	home, _ := lookup("HOME")
	if runtime.GOOS == "windows" && !filepath.IsAbs(home) {
		if profile, _ := lookup("USERPROFILE"); profile != "" {
			home = profile
		}
	}
	if home == "" {
		return "", errors.New("HOME must be set")
	}
	if !filepath.IsAbs(home) {
		return "", errors.New("HOME must be an absolute path")
	}
	return home, nil
}

// ConfigHome returns an absolute XDG_CONFIG_HOME, or ~/.config when it is
// unset or relative.
func ConfigHome(lookup LookupEnv, home string) string {
	if xdg, ok := lookup("XDG_CONFIG_HOME"); ok && filepath.IsAbs(xdg) {
		return filepath.Clean(xdg)
	}
	return filepath.Join(home, ".config")
}

// BuildContext resolves every path from the given environment lookup, working
// directory, and store. Both lookup and cwd are injected so tests never touch
// the real environment or working directory. An empty store means the default
// ~/SourceDirName; any other store must be absolute.
func BuildContext(lookup LookupEnv, cwd, store string) (Context, error) {
	home, err := ResolveHome(lookup)
	if err != nil {
		return Context{}, err
	}
	if store == "" {
		store = filepath.Join(home, SourceDirName)
	}
	if !filepath.IsAbs(store) {
		return Context{}, fmt.Errorf("store must be an absolute path: %s", store)
	}
	store = filepath.Clean(store)

	envOr := func(key, fallback string) string {
		if value, _ := lookup(key); value != "" {
			return value
		}
		return fallback
	}

	sourceFile := filepath.Join(store, SourceFileName)
	codexHome := absoluteFrom(envOr("CODEX_HOME", filepath.Join(home, ".codex")), cwd)
	hermesHome := absoluteFrom(envOr("HERMES_HOME", filepath.Join(home, ".hermes")), cwd)
	museHome := filepath.Join(ConfigHome(lookup, home), "muse")

	ompConfigRoot := absoluteFrom(envOr("PI_CONFIG_DIR", ".omp"), home)

	// OMP_PROFILE present in the environment wins over PI_PROFILE even when it
	// holds an empty value.
	ompProfile := ""
	if profile, present := lookup("OMP_PROFILE"); present {
		ompProfile = profile
	} else {
		ompProfile, _ = lookup("PI_PROFILE")
	}

	var ompAgentDir string
	switch {
	case ompProfile != "":
		ompAgentDir = filepath.Join(ompConfigRoot, "profiles", ompProfile, "agent")
	default:
		if agentDir, _ := lookup("PI_CODING_AGENT_DIR"); agentDir != "" {
			ompAgentDir = absoluteFrom(agentDir, cwd)
		} else {
			ompAgentDir = filepath.Join(ompConfigRoot, "agent")
		}
	}

	harnesses := []Harness{
		{
			ID:          "claude",
			Name:        "Claude Code",
			Target:      filepath.Join(home, ".claude", "CLAUDE.md"),
			SkillsDir:   filepath.Join(home, ".claude", "skills"),
			Settings:    filepath.Join(home, ".claude", "settings.json"),
			Executables: []string{"claude"},
			InstallDirs: []string{filepath.Join(home, ".claude")},
		},
		{
			ID:          "codex",
			Name:        "Codex",
			Target:      filepath.Join(codexHome, "AGENTS.md"),
			SkillsDir:   filepath.Join(home, ".agents", "skills"),
			Executables: []string{"codex"},
			InstallDirs: []string{codexHome},
		},
		{
			// Cursor keeps global user rules in its settings, not in a file,
			// so it has no global instructions target.
			ID:          "cursor",
			Name:        "Cursor",
			SkillsDir:   filepath.Join(home, ".cursor", "skills"),
			Executables: []string{"cursor", "cursor-agent"},
			InstallDirs: []string{filepath.Join(home, ".cursor")},
		},
		{
			ID:          "opencode",
			Name:        "OpenCode",
			Target:      filepath.Join(home, ".config", "opencode", "AGENTS.md"),
			SkillsDir:   filepath.Join(home, ".config", "opencode", "skills"),
			Executables: []string{"opencode"},
			InstallDirs: []string{filepath.Join(home, ".config", "opencode")},
		},
		{
			ID:          "pi",
			Name:        "Pi",
			Target:      filepath.Join(home, ".pi", "agent", "AGENTS.md"),
			SkillsDir:   filepath.Join(home, ".pi", "agent", "skills"),
			Executables: []string{"pi"},
			InstallDirs: []string{filepath.Join(home, ".pi", "agent")},
		},
		{
			ID:          "omp",
			Name:        "OMP",
			Target:      filepath.Join(ompAgentDir, "AGENTS.md"),
			SkillsDir:   filepath.Join(ompAgentDir, "skills"),
			Executables: []string{"omp", "oh-my-pi"},
			InstallDirs: []string{ompAgentDir, ompConfigRoot},
		},
		{
			ID:          "grok",
			Name:        "Grok",
			Target:      filepath.Join(home, ".grok", "AGENTS.md"),
			SkillsDir:   filepath.Join(home, ".grok", "skills"),
			Executables: []string{"grok"},
			InstallDirs: []string{filepath.Join(home, ".grok")},
		},
		{
			ID:          "hermes",
			Name:        "Hermes Agent",
			Target:      filepath.Join(hermesHome, "AGENTS.md"),
			SkillsDir:   filepath.Join(hermesHome, "skills"),
			Executables: []string{"hermes"},
			InstallDirs: []string{hermesHome},
		},
		{
			ID:          "muse",
			Name:        "Muse Code",
			Target:      filepath.Join(museHome, "AGENTS.md"),
			SkillsDir:   filepath.Join(museHome, "skills"),
			Executables: []string{"muse"},
			InstallDirs: []string{museHome},
		},
		{
			ID:          "antigravity",
			Name:        "Antigravity",
			Target:      filepath.Join(home, ".gemini", "AGENTS.md"),
			SkillsDir:   filepath.Join(home, ".gemini", "config", "skills"),
			Executables: []string{"agy", "antigravity"},
			// Antigravity's file tools refuse to read through a symlink
			// whose target is outside its own directories, so its skills
			// and instructions must be real files.
			Copy: true,
			InstallDirs: []string{
				filepath.Join(home, ".gemini", "antigravity"),
				filepath.Join(home, ".gemini", "antigravity-cli"),
				filepath.Join(home, ".gemini", "antigravity-ide"),
			},
		},
	}

	if runtime.GOOS == "windows" {
		// Creating a symlink on Windows needs Developer Mode or an elevated
		// shell, so every harness gets copies unless the config says otherwise.
		for i := range harnesses {
			harnesses[i].Copy = true
		}
	}

	path, _ := lookup("PATH")
	return Context{
		Home:       home,
		Store:      store,
		SourceFile: sourceFile,
		CodexHome:  codexHome,
		Harnesses:  harnesses,
		path:       path,
		cwd:        cwd,
	}, nil
}

// WithCopy returns a copy of the context whose harnesses use the given copy
// overrides, by harness ID. An ID that names no harness is an error.
func (c Context) WithCopy(overrides map[string]bool) (Context, error) {
	harnesses := slices.Clone(c.Harnesses)
	for id, copy := range overrides {
		i := slices.IndexFunc(harnesses, func(h Harness) bool { return h.ID == id })
		if i < 0 {
			return Context{}, fmt.Errorf("copy: unknown harness %q (known: %s)", id, strings.Join(IDs(harnesses), ", "))
		}
		harnesses[i].Copy = copy
	}
	c.Harnesses = harnesses
	return c, nil
}

// IDs returns the IDs of harnesses, in order.
func IDs(harnesses []Harness) []string {
	ids := make([]string, len(harnesses))
	for i, h := range harnesses {
		ids[i] = h.ID
	}
	return ids
}

// Cwd returns the working directory captured when the context was built.
func (c Context) Cwd() string { return c.cwd }

// MissingPath reports whether err means the path does not exist. The
// TypeScript implementation treats ENOENT and ENOTDIR as missing; Go maps
// only ENOENT to fs.ErrNotExist.
func MissingPath(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// SourceFileExists reports whether the canonical instructions file exists. A
// broken symlink or a non-regular file at that path is an error.
func SourceFileExists(ctx Context) (bool, error) {
	info, err := os.Lstat(ctx.SourceFile)
	if err != nil {
		if MissingPath(err) {
			return false, nil
		}
		return false, err
	}

	if info.Mode()&fs.ModeSymlink != 0 {
		target, err := os.Stat(ctx.SourceFile)
		if err != nil {
			if MissingPath(err) {
				return false, fmt.Errorf("canonical instructions path is a broken symlink: %s; no changes made", ctx.SourceFile)
			}
			return false, err
		}
		if !target.Mode().IsRegular() {
			return false, fmt.Errorf("canonical instructions path is not a regular file: %s; no changes made", ctx.SourceFile)
		}
		return true, nil
	}

	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("canonical instructions path is not a regular file: %s; no changes made", ctx.SourceFile)
	}
	return true, nil
}

// AssertSourceFile errors when no canonical instructions file is present.
func AssertSourceFile(ctx Context) error {
	exists, err := SourceFileExists(ctx)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("missing canonical instructions file: %s; no changes made", ctx.SourceFile)
	}
	return nil
}

// SamePath reports whether a and b are spellings of one path. The comparison is
// lexical, and ignores case on Windows.
func SamePath(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// linkPointsAt reports whether the symlink at linkPath points at source. A
// relative destination is resolved against the link's own directory and both
// sides are cleaned, so semantically identical spellings compare equal.
// Resolution is lexical only: symlinks inside the destination are never
// followed, so a canonical source that is itself a symlink keeps its identity.
func linkPointsAt(linkPath, source string) (bool, error) {
	dest, err := os.Readlink(linkPath)
	if err != nil {
		return false, err
	}
	if !filepath.IsAbs(dest) {
		dest = filepath.Join(filepath.Dir(linkPath), dest)
	}
	return SamePath(dest, source), nil
}

// TargetState classifies the filesystem entry at target relative to source,
// which may be a file or a directory.
func TargetState(target, source string) (State, error) {
	info, err := os.Lstat(target)
	if err != nil {
		if MissingPath(err) {
			return Absent, nil
		}
		return "", err
	}

	if info.Mode()&fs.ModeSymlink != 0 {
		managed, err := linkPointsAt(target, source)
		if err != nil {
			return "", err
		}
		if managed {
			return Managed, nil
		}
		return Symlink, nil
	}
	return Path, nil
}

// windowsExecutables are the extensions a command can have on Windows, where
// the extension rather than a permission bit makes a file executable.
var windowsExecutables = []string{".com", ".exe", ".bat", ".cmd"}

// HasExecutable reports whether name resolves to an executable file on
// searchPath. An empty PATH entry (including an unset PATH) searches cwd.
func HasExecutable(name, searchPath, cwd string) bool {
	entries := filepath.SplitList(searchPath)
	if len(entries) == 0 {
		entries = []string{""}
	}
	for _, entry := range entries {
		if entry == "" {
			entry = cwd
		}
		candidate := filepath.Join(entry, name)
		if !filepath.IsAbs(candidate) {
			candidate = filepath.Join(cwd, candidate)
		}
		if runtime.GOOS == "windows" {
			for _, ext := range windowsExecutables {
				if info, err := os.Stat(candidate + ext); err == nil && info.Mode().IsRegular() {
					return true
				}
			}
			continue
		}
		info, err := os.Stat(candidate)
		if err != nil {
			continue
		}
		if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		return true
	}
	return false
}

func isDirectory(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		if MissingPath(err) {
			return false, nil
		}
		return false, err
	}
	return info.IsDir(), nil
}

// IsInstalled reports whether harness looks installed: its target is already
// managed, one of its executables is on PATH, or one of its install
// directories exists.
func IsInstalled(h Harness, ctx Context) (bool, error) {
	state, err := TargetState(h.Target, ctx.SourceFile)
	if err != nil {
		return false, err
	}
	if state == Managed {
		return true, nil
	}
	for _, executable := range h.Executables {
		if HasExecutable(executable, ctx.path, ctx.cwd) {
			return true, nil
		}
	}
	for _, dir := range h.InstallDirs {
		ok, err := isDirectory(dir)
		if err != nil {
			return false, err
		}
		if ok {
			return true, nil
		}
	}
	return false, nil
}

// DisplayPath renders path relative to home with a ~ prefix, or unchanged
// when it is not below home. A shortened path uses forward slashes on every
// system; PowerShell and Git Bash both accept it.
func DisplayPath(path, home string) string {
	rel, err := filepath.Rel(home, path)
	if err != nil {
		return path
	}
	if rel == "." {
		return "~"
	}
	if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "~/" + filepath.ToSlash(rel)
	}
	return path
}

// HasInstructions reports whether h has a global instructions target. Cursor
// keeps user rules in its settings, so it is skills-only here.
func (h Harness) HasInstructions() bool {
	return h.Target != ""
}

// WithInstructions filters harnesses to those that support a global
// instructions file.
func WithInstructions(harnesses []Harness) []Harness {
	var filtered []Harness
	for _, h := range harnesses {
		if h.HasInstructions() {
			filtered = append(filtered, h)
		}
	}
	return filtered
}

// WithSettings filters harnesses to those whose settings file loadout can
// merge settings into.
func WithSettings(harnesses []Harness) []Harness {
	var filtered []Harness
	for _, h := range harnesses {
		if h.Settings != "" {
			filtered = append(filtered, h)
		}
	}
	return filtered
}

// Visible returns the harnesses with a global instructions target to show: all
// of them when showAll is set, otherwise only the installed ones.
func Visible(ctx Context, showAll bool) ([]Harness, error) {
	candidates := WithInstructions(ctx.Harnesses)
	if showAll {
		return candidates, nil
	}
	var visible []Harness
	for _, h := range candidates {
		installed, err := IsInstalled(h, ctx)
		if err != nil {
			return nil, err
		}
		if installed {
			visible = append(visible, h)
		}
	}
	return visible, nil
}

// VisibleSkills returns the harnesses to show in the skills matrix: all of
// them when showAll is set, otherwise only the installed ones.
func VisibleSkills(ctx Context, showAll bool) ([]Harness, error) {
	if showAll {
		return ctx.Harnesses, nil
	}
	var visible []Harness
	for _, h := range ctx.Harnesses {
		installed, err := IsInstalled(h, ctx)
		if err != nil {
			return nil, err
		}
		if installed {
			visible = append(visible, h)
		}
	}
	return visible, nil
}

// SkillUnavailableReason reports why a harness cannot accept a skill name, or
// "" when the pair is allowed. Only Claude Code reserves skill names.
func SkillUnavailableReason(h Harness, name string) string {
	if h.ID != "claude" {
		return ""
	}
	lower := strings.ToLower(name)
	switch {
	case lower == "synced":
		return `Claude reserves the name "synced" for skills synced from claude.ai`
	case lower == "anthropic-skills" || strings.HasPrefix(lower, "anthropic-skills:"):
		return `Claude reserves the "anthropic-skills" namespace for synced skills`
	}
	return ""
}

// absoluteFrom resolves value against base when it is not already absolute,
// matching node:path resolve.
func absoluteFrom(value, base string) string {
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Join(base, value)
}
