# loadout

`loadout` is a Go CLI and TUI that downloads global instructions and skills
from the [Loadout](../README.md) repository into a managed store, then symlinks
them into the global locations of supported AI coding harnesses. Harnesses
that cannot read through symlinks, and every harness on Windows, get copies
instead (see [Copy mode](#copy-mode)). It runs on macOS, Linux, and Windows.

```text
~/.loadout/                           the store (default path)
├── .loadout.json                     what loadout installed
├── AGENTS.global.md
├── settings/claude.json              Claude Code settings to merge
└── skills/<group>/<name>/SKILL.md
```

The store mirrors the repository layout. The instructions file is not named
`AGENTS.md`, so agents working in a checkout don't load it as project
instructions.

Links are per file and per skill. Existing files, directories, and unrelated
symlinks are never overwritten. The store is the single source of truth:
copies are overwritten from it, never the other way round. Claude Code's
`settings.json` is neither linked nor copied: loadout
[merges settings into it](#claude-code-settings).

> **Upgrading from agent-links 0.6.x:** the tool is now `loadout`. Its store
> defaults to `~/.loadout` (was `~/.global-agents`), its config lives in
> `~/.config/loadout/` (was `~/.config/agent-links/`), and its store manifest
> is `.loadout.json` (was `.agent-links.json`). Nothing is migrated, and links
> into the old store are not shown as managed. To switch:
>
> 1. With agent-links 0.6.x, clear every link in the Harnesses tab (or run
>    `agent-links unlink` and clear `agent-links skills`).
> 2. Delete the old store and `~/.config/agent-links/` if you no longer need
>    them.
> 3. With `loadout`, download items in the Catalog tab, then link them in the
>    Harnesses tab.

## Run

One-shot, no install, no `PATH` changes:

```sh
curl -fsSL https://raw.githubusercontent.com/johnnymayodev/loadout/main/loadout/run.sh | bash
```

On Windows, in PowerShell (Git Bash can use the command above):

```powershell
irm https://raw.githubusercontent.com/johnnymayodev/loadout/main/loadout/run.ps1 | iex
```

Swap `main` for a tag or commit SHA to pin the script. It downloads the
release binary for this machine, verifies its checksum, caches it, and reads
items from the GitHub repository.

From a clone, run the committed binary instead. It needs no Go and no network,
and it reads items from the clone:

```sh
git clone https://github.com/johnnymayodev/loadout.git
```

```sh
cd loadout
```

```sh
./loadout/run.sh
```

In PowerShell, run `powershell -ExecutionPolicy Bypass -File loadout\run.ps1`
instead.

`run.sh` verifies `loadout/bin/loadout-<target>` against
`loadout/bin/checksums.txt` and refuses to run a modified binary. If the
clone has no committed binary for this machine, it downloads the release
binary instead. Running `loadout/bin/loadout-<target>` directly also
reads items from its clone.

## Install

No Go required. Download the release binary into `~/.local/bin`:

```sh
tag=vX.Y.Z   # a tag from https://github.com/johnnymayodev/loadout/releases
```

```sh
target=darwin-arm64   # or darwin-x64, linux-x64, linux-arm64
```

```sh
mkdir -p ~/.local/bin
```

```sh
curl -fsSL -o ~/.local/bin/loadout \
  "https://github.com/johnnymayodev/loadout/releases/download/$tag/loadout-$target"
```

```sh
chmod +x ~/.local/bin/loadout
```

On Windows, in PowerShell:

```powershell
$tag = 'vX.Y.Z'   # a tag from https://github.com/johnnymayodev/loadout/releases
```

```powershell
New-Item -ItemType Directory -Force "$HOME\.local\bin"
```

```powershell
irm "https://github.com/johnnymayodev/loadout/releases/download/$tag/loadout-windows-x64.exe" -OutFile "$HOME\.local\bin\loadout.exe"
```

The Windows binary is not code-signed, so SmartScreen or antivirus software may
question it. Verify it first (see [Releases and security](#releases-and-security)).

With Go 1.27.2+, install from source instead:

```sh
GOBIN=~/.local/bin go install github.com/johnnymayodev/loadout/loadout/cmd/loadout@latest
```

Or build from a checkout:

```sh
cd loadout/loadout
```

```sh
go build -o ~/.local/bin/loadout ./cmd/loadout
```

Make sure `~/.local/bin` is on `PATH`, then check `loadout --version`.
Cross-build any release target with `sh build.sh <target> [outfile]`:
`darwin-arm64`, `darwin-x64`, `linux-arm64`, `linux-x64`, `windows-x64`. Linux
builds are static (glibc and musl). Windows on Arm runs the x64 build through
emulation.

## Usage

```text
loadout                          download items and link them into harnesses
loadout --all                    same, offering every supported harness
loadout --list [--all]           print the detected (or all) instruction targets
loadout link                     preview and confirm linking all supported harnesses
loadout unlink                   preview and confirm removal of managed links
loadout skills [--all]           open the Harnesses tab (non-terminal: skills table)
loadout skills --list [--all]    print the installed skills matrix
loadout skills link <skill>      preview and confirm linking one skill and the skills it requires
loadout skills unlink <skill>    preview and confirm unlinking one skill
loadout settings --list          print how the Claude Code settings differ from the store's
loadout settings link            preview and confirm adding the settings to ~/.claude/settings.json
loadout settings link --replace  same, also replacing values that differ
loadout settings unlink          preview and confirm removing the settings loadout added
loadout sync                     re-copy stale copies and fix each managed link's form, without prompting
loadout catalog                  same as loadout (non-terminal: catalog --list)
loadout catalog --list           print every item in the source and its store state
loadout --help                   print usage
loadout --version                print the version
```

Options for bare `loadout` and `catalog`:

```text
--repo owner/name[@ref]              read items from a GitHub repository (ref defaults to main)
--source <path>                      read items from a local checkout (wins over --repo)
```

- Without either option, items come from the committed binary's own clone
  when there is one, otherwise from the saved repository (default
  `johnnymayodev/loadout@main`). `--repo` is not saved.
- `--list`, `skills --list`, and `catalog --list` are read-only and
  scriptable.
- Every command links only what the store manifest lists as installed.
- Removing links requires a terminal. Without one, the other commands fall
  back to plain-text prompts and require a typed `yes` to apply: bare
  `loadout` asks whether to manage instructions or skills, and `catalog`
  prints `catalog --list`. Downloading, updating, and deleting items, and
  Settings, are terminal-only.
- `HOME` must be absolute. On Windows, `USERPROFILE` is used when `HOME` is
  unset or not a Windows path.

### Tabs

In a terminal, `loadout` and `catalog` open on the Catalog tab and
`skills` opens on the Harnesses tab. Every change goes through a review
screen that shows the exact plan before anything happens.

- **Catalog** lists `AGENTS.global.md`, `settings/claude.json`, and every
  skill in the source, grouped by folder. Mark items to download (`[+]`), update (`[↑]`), or delete
  (`[-]`). `↑ update` means the source has different content, and `(local
  edits)` means the store copy changed since it was installed; the review
  warns before those edits are lost. Deleting an item removes its managed
  links in every harness first. A file already in the store that matches the
  source is recorded as installed without copying. If the download fails, the
  tab shows installed items only. Press `h` on a row for a short note on how
  to use that skill and what it requires. Selecting a skill also selects the
  skills it requires, and a skill another selected skill requires cannot be
  deselected.
- **Harnesses** is a matrix of installed items (rows) by harnesses
  (columns). `AGENTS.global.md` is the first row, and
  `settings/claude.json` follows it for Claude Code only. Toggle cells to link or
  unlink. The same requirements hold in each harness: linking a skill links
  the skills it requires there, and a skill stays linked while a skill linked
  in that harness requires it.
  A `↻` cell is a managed copy or link that is out of sync with the store;
  the review resyncs it.
- **Settings** shows the store path, the repository, and which harnesses
  copy. Changing the store path moves the store and repoints every harness
  symlink into it, in one reviewed plan. Changing the repository downloads
  the new catalog. Editing Copy opens a checklist of the detected harnesses
  (every supported one with `--all`): toggle the ones that should get copies,
  and the review saves the setting and converts the affected destinations in
  one plan. Harnesses that are not listed keep their current setting.

| Screen     | Keys                                                                                   |
| ---------- | -------------------------------------------------------------------------------------- |
| Any tab    | `tab`/`shift+tab` or `1`-`3` switch tabs, `q` quit, `?` all keys                       |
| Catalog    | `↑`/`↓` move, `h` how to use, `space` download or delete, `g` toggle group, `a` select all, `n` select none, `u` update, `U` update all, `r` reset, `enter` review |
| Harnesses  | `↑`/`↓` items, `←`/`→` harnesses, `space` toggle, `s` toggle row (item in every harness), `c` toggle column (every item in harness), `a` select all, `n` select none, `r` reset, `enter` review |
| Settings   | `↑`/`↓` move, `enter` edit; while editing, `enter` review and `esc` cancel; in the Copy checklist, `↑`/`↓` move and `space` toggle |
| Review     | `enter` apply, `esc` back, `pgup`/`pgdown` scroll, `ctrl+c` cancel                     |

With pending changes, switching tabs is blocked and `q` asks again before
quitting.

## Store and config

The config file is `${XDG_CONFIG_HOME:-~/.config}/loadout/config.json`
(absolute `XDG_CONFIG_HOME` only):

```json
{
  "store": "/Users/me/.loadout",
  "repo": "johnnymayodev/loadout@main",
  "copy": { "antigravity": true, "claude": false }
}
```

A missing file means the defaults: the store at `~/.loadout`, the
repository `johnnymayodev/loadout@main`, and copies only for Antigravity (for
every harness on Windows).
`copy` overrides the default per harness ID; an unknown ID is an error. The
Settings tab writes this file.

- `.loadout.json` in the store records each installed item with its
  source and content hash, each copy loadout wrote with its target and
  content hash, and the settings it added to `~/.claude/settings.json`. loadout only overwrites or deletes items listed
  there, so a hand-made file in the store is never touched.
- Repositories download as one tarball from `codeload.github.com`. Only
  `AGENTS.global.md`, `settings/claude.json`, and `skills/` are kept. Links, unsafe paths, and
  oversized archives are rejected.
- Skill names must be unique across groups, because harness skill
  directories are flat. A duplicate shows as unavailable in the Catalog.
- A new store path must be absolute or start with `~/`, outside the current
  store, and either missing or an empty directory. Across filesystems the
  store is copied and checked, and the old copy is removed last. If any step
  fails, the earlier steps are undone.
- If the store is a git clone or a symlink, Settings asks for a different
  path. Setting one leaves the clone and its links where they are.

## Supported harnesses

| Harness      | Instructions                                             | Skills                         |
| ------------ | -------------------------------------------------------- | ------------------------------ |
| Claude Code  | `~/.claude/CLAUDE.md`                                     | `~/.claude/skills`           |
| Codex        | `$CODEX_HOME/AGENTS.md` (default `~/.codex/AGENTS.md`)    | `~/.agents/skills`           |
| Cursor       | —                                                         | `~/.cursor/skills`           |
| OpenCode     | `~/.config/opencode/AGENTS.md`                            | `~/.config/opencode/skills`  |
| Pi           | `~/.pi/agent/AGENTS.md`                                   | `~/.pi/agent/skills`         |
| omp          | `<agent dir>/AGENTS.md` (default `~/.omp/agent/...`)      | `<agent dir>/skills`         |
| Grok         | `~/.grok/AGENTS.md`                                       | `~/.grok/skills`             |
| Hermes Agent | `$HERMES_HOME/AGENTS.md` (default `~/.hermes/AGENTS.md`)  | `$HERMES_HOME/skills`        |
| Muse Code    | `$XDG_CONFIG_HOME/muse/AGENTS.md`                         | `$XDG_CONFIG_HOME/muse/skills` |
| Antigravity  | `~/.gemini/AGENTS.md`                                     | `~/.gemini/config/skills`    |

- Only detected harnesses appear unless you pass `--all`. A harness counts as
  detected when its instructions file is already a managed link, its
  executable is on `PATH`, or its config directory exists.
- Cursor has no global instructions file; its instructions cell is
  unavailable.
- OMP follows `PI_CONFIG_DIR`, `OMP_PROFILE`/`PI_PROFILE`, and
  `PI_CODING_AGENT_DIR`; Hermes follows `HERMES_HOME`; Muse Code follows an
  absolute `XDG_CONFIG_HOME`.
- Claude reserves the skill names `synced` and the `anthropic-skills` namespace.
- A non-empty `$CODEX_HOME/AGENTS.override.md` takes precedence over `AGENTS.md`.

## Copy mode

Some harnesses resolve symlinks and refuse paths outside their own
directories; Antigravity blocks reads under `~/.loadout`. For these,
loadout writes a real copy of the item instead of a symlink.

- On Windows every harness copies by default, because creating a symlink there
  needs Developer Mode or an elevated shell. With Developer Mode on, you can
  switch harnesses to symlinks.
- Copy mode is set per harness. Antigravity copies by default; change it in
  Settings or with `copy` in `config.json`.
- A copy is managed only when `.loadout.json` records it. Unrecorded files
  at the target are conflicts and are never overwritten.
- A copy is out of sync when its content differs from the store (an edit to
  the copy, or a store update), or when a managed entry has the wrong form for
  its harness (a symlink where a copy belongs, or the reverse).
- Updating an item in the Catalog re-copies its copies. The Harnesses tab
  marks out-of-sync entries with `↻` and its review resyncs them, and
  `loadout sync` resyncs everything without prompting. Changes made to a
  copy are overwritten.
- Each copy is written beside its target and swapped in, so a failure leaves
  the old entry in place. Skills containing symlinks or special files cannot
  be copied.
- Releases before copy mode reject a manifest that records copies.

## Claude Code settings

`settings/claude.json` holds settings that loadout adds to Claude Code's user
settings file, `~/.claude/settings.json`. That file is also yours and Claude
Code's to change, so loadout edits it in place. Download the item in the
Catalog tab, then turn it on for Claude Code in the Harnesses tab or run
`loadout settings link`.

- Each value inside the objects of `settings/claude.json` is merged on its own.
  Every other key keeps its value, order, and formatting. An array is one
  value; its items are not merged.
- A missing file is created with only these settings. Nothing is written when
  every setting is already there.
- A setting that already has a different value is a conflict: it is shown and
  left alone, and the rest is merged. `loadout settings link` then exits `1`.
  `loadout settings link --replace` replaces those values; the old ones are
  shown in the review but not kept.
- A file that is not valid JSON (comments included), or whose top level or a
  setting's parent (such as `attribution`) is not an object, is left untouched
  with an error.
- `.loadout.json` records the values loadout added. `loadout settings unlink`,
  turning the cell off, or deleting the item removes those values if they are
  unchanged. Settings that were there before, or that you changed since, stay.
- Updating the item in the Catalog, or `loadout sync`, adds settings that are
  missing and updates values loadout added. Neither replaces a conflict.
- The file is replaced atomically and keeps its permissions. When it is a
  symlink, the file it points at changes and the link stays. If it changes
  between the review and the write, nothing is written.
- Settings can include hooks and permissions, which let Claude Code run
  commands. The review lists every value; read it when the source is not yours.
- `CLAUDE_CONFIG_DIR` is not followed.
- Releases before settings support reject a manifest that records them.

## Skills

- A skill is a `skills/<group>/<name>` directory with a regular `SKILL.md`;
  the directory name is the skill name.
- The whole directory is linked, so scripts, references, and assets come along.
- loadout reads two keys from the frontmatter's `metadata` map and leaves the
  rest to each harness: `usage`, the note `h` shows in the Catalog, and
  `requires`, the space-separated names of the skills this one needs:

  ```yaml
  metadata:
    usage: "Say 'full send' to have the agent build, prove, review, open a PR, and merge it on its own."
    requires: review-loop pull-requesting
  ```

- Required skills are downloaded and linked together. A skill cannot be
  deleted or unlinked while a skill that requires it is still selected or
  linked, and `skills link` fails when a required skill is not installed.
  Bulk selections skip skills whose requirements are unavailable, and bulk
  removals keep skills that are still required.
- Conflict cells (`!`) are never overwritten; unavailable cells (`–`) show a
  reason.
- Links are created before any removal, so a failed create leaves existing links
  in place.

## Exit codes

| Code | Meaning                                                                      |
| ---- | ---------------------------------------------------------------------------- |
| `0`  | Success, cancellation, declined confirmation, or nothing to do               |
| `1`  | Runtime or validation error (bad `HOME` or config, broken store, conflict, no TTY, `catalog --list` offline) |
| `2`  | Invalid command or arguments                                                 |

The runner passes these through and adds `1` (checksum mismatch or failed
download), `2` (unsupported platform), `126`/`127` (cannot launch or missing
utility), and `129`/`130`/`143` (signal).

## Development

```sh
cd loadout/loadout
go run ./cmd/loadout --source ..

gofmt -l .
go vet ./...
go test ./...
go build ./...
```

Tests are hermetic; point `HOME` at a temp directory for manual runs.

## Releases and security

- Releases are tag-driven; bump the version in `run.sh` and `run.ps1` and push the matching
  `vX.Y.Z` tag. The release workflow then opens a PR that commits the
  binaries to `bin/`.
- Verify any asset with
  `gh attestation verify <file> --repo johnnymayodev/loadout`.
- See [`SECURITY.md`](SECURITY.md) for reporting and what checksums prove.
