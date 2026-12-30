# AGENTS.md

## What this project is

`loadout` is a standalone Go CLI and full-screen TUI. It downloads global
instructions and skills from a source (a checkout of the monorepo, or a GitHub
tarball of it) into a managed store, then symlinks the installed items into
the global locations used by supported AI coding harnesses (Claude Code,
Codex, Cursor, OpenCode, Pi, OMP, Grok, Hermes Agent, Muse Code, and
Antigravity).

The store defaults to `~/<harness.SourceDirName>` (`~/.loadout`) and
mirrors the monorepo root:

```text
<store>/
├── .loadout.json                   (store.ManifestName) what the tool installed
├── AGENTS.global.md                (harness.SourceFileName)
├── settings/claude.json            (harness.SettingsFileName) merged, never linked
└── skills/<group>/<name>/SKILL.md
```

The instructions file is deliberately not named `AGENTS.md`, so agents working
in a checkout don't load it. Only items listed in the manifest are linked,
from every group. A store without a manifest shows nothing installed.
Stores, configs, and manifests from `agent-links` 0.6.x (the tool's former
name) are not migrated: a deliberate clean break, documented in the README. Every path is resolved from the
absolute `HOME` the CLI receives.

Each instructions file and each skill directory is linked individually. The
tool never replaces a harness's whole configuration or skills directory, and it
never overwrites an existing file, directory, or unrelated symlink. Harnesses
in copy mode (`Harness.Copy`, Antigravity by default, overridable per harness
in the config's `copy` map; every harness on Windows) get a recorded copy instead of a symlink; the store
stays the single source of truth.

`README.md` is the user-facing source of truth for commands, the tabs, the
supported-harness table, exit codes, and installation. Keep it in sync with
behavior changes; this file is the contributor/agent guide.

This module lives in the `loadout/` directory of the `johnnymayodev/loadout`
monorepo; run every Go and shell command below from `loadout/`. The module
path is `github.com/johnnymayodev/loadout/loadout` and the entry point is
`cmd/loadout`. The GitHub workflows live at the repository root in
`.github/workflows/`.

## How it works

### Entry point and packages

```text
cmd/loadout/main.go   calls cli.Run(os.Args[1:]) and exits with its code
internal/cli              argument dispatch, every flow, exit-code wrapping
internal/harness          environment/path resolution, harness definitions,
                          target-state classification, installation detection
internal/skill            skill name validation, matrix cell keys, SKILL.md
                          metadata (usage, requires), and requirement sets
internal/config           config file (store path, source repo, copy overrides) load and save
internal/settings         JSON settings merge that edits the document's bytes
internal/store            store manifest, item content hash, local-edit detection
internal/catalog          source catalogs (local checkout or GitHub tarball)
internal/plan             planning, applying, and rendering symlink and copy mutations
internal/ui               plain-text Prompter and the Bubble Tea tabs (Catalog,
                          Harnesses matrix, Settings)
internal/runner           tests for run.sh and run.ps1 (test-only package)
internal/testenv          helpers that let tests run on Windows (imported by tests only)
internal/e2e              PTY tests for the built binary (test-only package)
```

The flow is: `cli.Run` builds a `harness.Context` from `HOME` and the
environment, dispatch selects a flow, the flow builds a plan in `internal/plan`,
the user reviews it through `internal/ui`, and applying a link plan performs
only `os.Symlink`/`os.Remove` operations on the planned destinations. Store
plans write only inside the store (plus the harness links of deleted items),
and a store move also repoints harness symlinks and saves the config.

`cli.Options` injects the environment lookup, working directory, streams, and
interactive flag. Tests use `cli.RunWith` with `t.TempDir()` and never touch
the real home directory. Preserve that seam when adding commands.

### Harness resolution

`harness.BuildContext` resolves every path once from `HOME` (which must be set
to an absolute path), the store path, and these optional overrides:

- `CODEX_HOME` for Codex's instructions file (skills stay at `~/.agents/skills`)
- `HERMES_HOME` for both Hermes targets
- an absolute `XDG_CONFIG_HOME` for Muse Code (`<xdg>/muse`)
- `PI_CONFIG_DIR`, `OMP_PROFILE`/`PI_PROFILE`, and `PI_CODING_AGENT_DIR` for
  OMP/Pi agent directories

The store path comes from `store` in
`${XDG_CONFIG_HOME:-~/.config}/loadout/config.json` (absolute
`XDG_CONFIG_HOME` only, like Muse Code). A missing file or an empty `store`
means `~/<harness.SourceDirName>`; a missing `repo` means
`config.DefaultRepo`. `cli.RunWith` loads the config after validating `HOME`,
so a bad config is a runtime error (exit `1`). Only the Settings tab writes
it; `--repo` is never saved.

The source is, in order: `--source`, `--repo`, the checkout holding the
running binary (`checkoutOf`: exactly `<checkout>/loadout/bin/<name>`,
with `AGENTS.global.md` and `skills/` at the checkout root), then the saved
repo. `cli.Options.Executable` carries the binary path; `Run` fills it and
tests set it.

The store's `.loadout.json` manifest (`internal/store`) lists the items the
tool installed, with their source and a content hash. Hashes cover relative
paths, file bytes, directories, and the executable bit, not other permission
bits; a store item that no longer matches its recorded hash has local edits.
The manifest's `copies` list records each copy written into a harness (target,
item ID, hash at write time). Older binaries reject a manifest with `copies`,
because manifests are decoded with unknown fields disallowed. The `merges`
list records, per harness settings file, the values loadout added; the same
applies to it.

`store.LoadInstalled` is the only way flows learn what to link: the
instructions flag and every installed skill, sorted by name. An installed
item missing from the store, or two installed skills with one name, is an
error. `store.Unusable` reports a store that is a git clone or a symlink;
Settings warns about it.

`internal/catalog` lists `AGENTS.global.md`, `settings/claude.json`, and every
`skills/<group>/<name>` with a regular `SKILL.md` from a source, read through
`fs.FS`: `LocalSource` for a checkout, or `FetchTarball` for one in-memory
GitHub tarball from `codeload.github.com`. The tarball reader rejects unsafe
names, entries outside the single top-level directory, and links or special
files where they would be kept, and caps the stream, kept bytes, and file
size. Skill names must be unique across groups; duplicates are unavailable.
Tests serve crafted tarballs from `httptest`; no test uses the network.

A harness counts as installed when its instructions target is already managed,
one of its executables is on `PATH`, or one of its install directories exists.
`--all` bypasses detection. Cursor has no global instructions file, so it is
omitted from instruction flows and appears only in the skills matrix.

### Windows

Windows differences are `runtime.GOOS == "windows"` branches next to the code
they change, not build-tagged files, so every platform compiles and vets them:

- `harness.ResolveHome` falls back to `USERPROFILE`, and `HasExecutable`
  matches by extension instead of the executable bit.
- `harness.BuildContext` sets `Copy` on every harness, because creating a
  symlink needs Developer Mode or an elevated shell.
- `store.HashFS` ignores the executable bit, which Windows does not store. A
  store is therefore not portable between Windows and Unix.
- Compare paths with `harness.SamePath`, which ignores case on Windows.
  `harness.DisplayPath` prints `~/` paths with forward slashes everywhere.
- Names from a catalog must pass `filepath.IsLocal`, which rejects device
  names and alternate data streams.
- `/dev/tty` does not exist, so `Options.TTY` is nil. Never store a nil
  `*os.File` in an `io.Reader`: Bubble Tea treats it as real input and dies.

### Plans and safety invariants

`harness.TargetState` classifies a destination as `managed` (symlink to the
canonical source), `symlink` (a different symlink), `path` (regular file or
directory), or `absent`. `plan.Ledger` refines that with the manifest's copies:
a `path` recorded as a copy of the item is managed too, and `Status` reports
whether a managed entry is stale (wrong form for its harness's mode, content
differs from the store, or recorded for another item) and whether a copy was
edited since it was written. Plans are built from that state and every
destination is re-checked immediately before mutation.

Keep these invariants when changing plan or flow code:

- Never overwrite or remove an existing file, directory, or unrelated symlink.
  Conflicts abort the whole instruction/skill link plan before any change.
- Reconcile applies links before removals, so a failed creation leaves existing
  managed links in place.
- Unlink only removes links this tool manages; everything else is reported as
  left untouched.
- Copies: only a path recorded in the manifest's `copies` is a managed copy.
  A copy is staged beside its target (`.loadout-<random>`) and renamed into
  place; a resync renames the old entry aside, swaps the new one in, and
  restores the old entry on failure. Record the copy after placing it, and
  forget it before removing it. Copying refuses symlinks and special files
  in the source. Plans apply create, then sync, then remove. `plan.Sync` and
  `loadout sync` resync every stale managed entry without a prompt; a store
  update re-copies the item's copies, and a failed re-copy only warns.
- Settings (`plan.SettingsPlan`) are merged into `Harness.Settings`, a file the
  user and the harness also write. `settings.Merge` computes the new bytes from
  the bytes read, so never decode and re-encode the document: that would lose
  key order, formatting, and large numbers. A plan holds both versions, and
  `replaceSettings` writes only while the file still matches the one that was
  planned. Update and remove only values recorded in `merges` that are
  unchanged; anything else that differs is a conflict, replaced only by
  `settings link --replace`. Empty strings are values. A merge that changes
  nothing must not write the file. Linked means a `merges` record exists, even
  an empty one. Add settings by editing `settings/claude.json`; no Go changes.
- Instructions and skills are independent; skills mode does not create or
  require the instructions file.
- Instruction and skill actions are planned and reviewed separately, and the
  review text must come from the same plan object that `Apply` executes.
- Skills come from the store manifest (`skills/<group>/<name>`), never from
  scanning the store. Only `metadata.usage` and `metadata.requires` are read
  from the frontmatter (`skill.ParseMeta`, single-line scalars only); each
  harness validates the rest.
- Requirements (`skill.Requires`) apply to the store in the Catalog and to
  each harness in the Harnesses matrix and the `skills link`/`unlink`
  commands: enabling a skill enables what it requires, and a skill cannot be
  disabled while an enabled skill requires it. A Catalog entry's
  requirements are the union of its source and store copies.
- Claude reserves the skill names `synced` and the `anthropic-skills`
  namespace. New links with those names are unavailable for Claude only;
  existing managed links can still be selected for cleanup.
- Store plans (`plan.Store`, `plan.ApplyStore`) only overwrite or delete
  items listed in the store manifest. An install whose destination already
  exists is adopted when its hash matches the source and otherwise left
  untouched. Items are staged in `<store>/.tmp-<random>/`, hash-checked, and
  renamed into place; the manifest is saved after each item. A failing item
  is rolled back alone (old copy restored, removed links re-created); earlier
  items stay done and later ones are not attempted.
- A delete removes the item's managed links in every harness (installed or
  not) before the item, reports other same-named destinations as untouched,
  and then removes group directories left empty. Local edits are flagged in
  the review, and the one confirmation covers them.
- A store move (`plan.Move`, `plan.ApplyMove`) accepts only an absolute path
  outside the current store that is missing or an empty directory. It renames
  the store (copying and verifying the whole tree, symlinks included, across
  filesystems), repoints every harness symlink into the old store (found in
  each instructions target and each skills directory entry, managed or not),
  then saves the config. Any failure undoes the earlier steps; a copied old
  store is removed only after the save. When the store is a git clone or a
  symlink, the plan only saves the new path and leaves the old store and its
  links alone.
- Exit `0` for success/cancellation/no-op, `1` for runtime or validation errors,
  and `2` for invalid commands or arguments. `run.sh` adds its own codes; see
  the README.

### Interactive versus plain text

When stdin and stdout are both terminals, bare `loadout`, `catalog`, and
`skills` run the tabbed program in `internal/ui/tabs.go`: the Catalog tab, the
Harnesses tab (the item-by-harness matrix of `internal/ui/skills.go`, hosted
through the `wizard` in `internal/ui/tui.go`), and the Settings tab in
`internal/ui/settings.go`. `cli.tuiState` holds the context and config the
tabs share; a Settings apply replaces them, and every tab is rebuilt after an
apply. Otherwise flows fall back to line prompts and read-only tables in
`internal/ui/plain.go`. `cli.Run` also opens `/dev/tty` as the TUI input to
avoid the macOS shutdown stall; `RunWith` leaves it nil for tests.

Removal always requires a terminal; without one, a non-empty removal plan is an
error. Store changes and Settings are terminal-only. `--list`,
`skills --list`, and `catalog --list` are read-only and scriptable.

## Development

Requirements: Go 1.27.2 or newer (the `go` directive in `go.mod`).

Run the CLI from a checkout:

```sh
go run ./cmd/loadout
```

That uses your real `HOME`, so it will read and can modify real harness
configuration if you confirm a plan. For manual testing, point `HOME` at a
throwaway directory:

```sh
tmp="$(mktemp -d)"
HOME="$tmp" go run ./cmd/loadout --all --source ..
```

`--source ..` reads the catalog from this checkout, so nothing is downloaded.
Use `--list`, `skills --list`, `catalog --list`, and non-interactive input to
inspect behavior without applying changes. The code has no external runtime
dependency.

## Testing

Run these checks from `loadout/` before opening a PR:

```sh
gofmt -l .          # must print nothing
go vet ./...
go test ./...
go build ./...
```

On Linux, CI only runs `go vet ./...` and `go build ./...`; it does not run tests
or check formatting, so run those locally. The release workflow runs the full
set above on Linux before it builds a release. A second CI job vets, builds,
and tests on Windows, because nothing else does.

On Windows, tests that need symlinks skip unless Developer Mode is on. Build
absolute paths in tests with `testenv.Path`, create links with
`testenv.Symlink`, and put Windows-only tests in `*_windows_test.go`.

Test layers:

- `internal/cli` — byte-for-byte golden scenarios in `internal/cli/testdata`.
  Each scenario has `.stdout`, `.stderr`, and `.exit` files, with `{{HOME}}`
  standing in for the temporary home. The goldens were captured from the
  former TypeScript reference implementation, so treat them as compatibility
  expectations, not disposable snapshots. Regenerate with
  `go test ./internal/cli -update` only when the output change is intentional
  and reviewed.
- `internal/settings` — merge tests, plus `FuzzMerge`, which checks that undoing
  a merge restores the document. After changing the byte editor, run
  `go test ./internal/settings -fuzz FuzzMerge -fuzztime 20s`.
- `internal/runner` — drives `run.sh` end to end with stub `curl`, `uname`, and
  downloaded-asset executables, including checkout mode with a committed
  stub binary. No network or release is required. Fixtures run a copy of
  `run.sh` outside the checkout, so the real `bin/` never changes the mode.
  On Windows it drives `run.ps1` instead, with the test binary as the asset.
- `internal/ui` — Bubble Tea model tests for the tabs: Catalog marks,
  Harnesses matrix, Settings editing, review, reload, and cancellation.
- `internal/e2e` — on Windows, drives the binary through a pseudo-console.
  Elsewhere, builds the binary and drives it through a real PTY (Python
  `pty.fork()` when available, otherwise `script(1)`; skips when neither
  exists). Covers tab switching, downloads, linking, the store move, review,
  signals, and terminal restoration. Wait on plain text markers: the raw
  output has escape codes between styled words.

Unit and model tests must stay hermetic: inject environment/streams through
`cli.Options`, use `t.TempDir()`, and do not read or write the developer's real
`HOME`.

## Build

`build.sh` cross-compiles any release target, defaulting to the host platform:

```sh
sh build.sh                          # dist/loadout-<host target>
sh build.sh linux-x64                # one release target
sh build.sh linux-x64 /tmp/loadout
```

Release targets are `darwin-arm64`, `darwin-x64`, `linux-arm64`, `linux-x64`,
and `windows-x64`. Output defaults to `dist/loadout-<target>` (`.exe` for
Windows); `dist/` is
gitignored. The script sets `CGO_ENABLED=0` (so Linux binaries are fully
static and run on glibc and musl), `-trimpath`, and `-ldflags "-s -w"`.

The binary reports its version with `--version`/`-v`: `build.sh` stamps the
value from `run.sh`'s `version=` line, an unstamped `go install` build falls back
to the module version, and a local checkout build reports `dev`. The release
version is pinned by `run.sh`'s `version=` line and the matching release
tag/assets.

`run.sh` is the release-pinned one-shot bootstrap. It downloads
`loadout-<target>` and `checksums-<target>.txt` from the GitHub release for
its `version=`, verifies SHA-256, caches them under
`${XDG_CACHE_HOME:-$HOME/.cache}/loadout/v<version>/<target>/`, and runs
the cached binary with the caller's arguments, cwd, environment, and umask.

`run.ps1` is the same bootstrap for PowerShell 5.1 and later. It caches under
`%LOCALAPPDATA%\loadout\cache\` and pins its own copy of the version, which the
release workflow and a test require to match `run.sh`.

Run as a file with `bin/checksums.txt` beside it (`./loadout/run.sh` in a
checkout), it instead verifies `bin/loadout-<target>` against that file
and runs it with no network and no cache; a mismatch exits `1` without running
it. A missing committed binary for this target falls back to the download
with a warning. `run.sh` passes no `--source`: the committed binary finds its
checkout itself, so commands that reject source flags keep working.

## Releases

Releases are tag-driven. GitHub Actions runs `.github/workflows/release.yml` on
any `v*` tag push.

The project `release` skill (`.claude/skills/release/`) runs this whole
procedure when asked to "release the next version", choosing the version from
the changes since the last tag. Keep it in sync with the steps below.

Release procedure:

1. Create a `release/vX.Y.Z` branch from an up-to-date `main`.
2. Update `version=` in `run.sh` and `$version` in `run.ps1` to `X.Y.Z` (no `v`
   prefix). Builds are stamped from `run.sh`.
3. Commit with the established subject:
   `build(release): bump the pinned run.sh version to X.Y.Z`
4. Open a PR, get it merged into `main`, and make sure CI is green.
5. From `main`, create a lightweight tag and push it:

   ```sh
   git tag vX.Y.Z
   git push origin vX.Y.Z
   ```

6. Wait for the Release workflow to finish and confirm the GitHub release
   contains all five `loadout-<target>` binaries (`.exe` for Windows), their
   `checksums-<target>.txt` files, and the tagged `run.sh` and `run.ps1`.
7. Download the five published `loadout-<target>` binaries and their
   `checksums-<target>.txt` files from the `vX.Y.Z` GitHub release, verify
   their SHA-256 checksums, replace `bin/` with them and one combined
   `bin/checksums.txt`, and open `chore(loadout): commit vX.Y.Z binaries` from
   `chore/loadout-vX.Y.Z-binaries`. Wait for CI to
   pass, then merge it into `main`.

The `validate` job runs the checks under "Testing" and enforces that the pushed tag is a
semantic version matching `v` + `run.sh`'s `version=`, strictly newer than the
latest release, and on `main`; any mismatch fails before building. The `build`
job cross-compiles all five targets on one Linux runner, stages `run.sh` and
`run.ps1` from the tag, verifies each binary's architecture and every per-target SHA-256
checksum file, and creates build-provenance attestations. The `publish` job
re-verifies the downloaded artifacts and that the staged scripts match the
tag, uploads them to a draft release created with `--generate-notes`, checks
the remote asset set, and then publishes it. Tags starting with `v0.` are
published as prereleases automatically; `v1.0.0` and later are normal releases.

The bootstrap does not work for a new version until that version's release
assets exist, so do not bump `run.sh` on `main` and leave the tag unpublished.
Never build or edit files in `bin/` by hand; only copy verified assets from the
published GitHub release in the binaries PR.
CI does not check `bin/`, so the checksum verification in step 7 is the only
check before merge; `run.sh` verifies the binary again when it runs.
`.gitattributes` marks them binary and generated.
