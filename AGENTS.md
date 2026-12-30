# AGENTS.md

## What this project is

This repository is the single source for one person's AI coding agent setup:
the global instructions every harness loads, the shared skills, and the
`loadout` tool that links both into each harness. It merges three former
repositories: `johnnymayodev/AGENTS.md`, `johnnymayodev/SKILLS.md`, and
`johnnymayodev/Global-AGENTS.md`. Their history is preserved here.

`loadout` reads its catalog from this repository: from a checkout, or
from a GitHub tarball of it. It downloads the items a user picks into a
separate store (`~/.loadout` by default) and links them from there. The
store mirrors the top-level layout, which is why the layout matters:

```text
AGENTS.md                        this file: how to work in this repository
README.md                        human overview, setup, and credits
AGENTS.global.md                 the global instructions (content, not instructions for you)
settings/claude.json             Claude Code settings loadout merges into ~/.claude/settings.json
skills/<group>/<name>/SKILL.md   skills grouped by folder (planning, development, shipping, ...)
loadout/                         Go CLI/TUI that downloads the items and symlinks them into harnesses
loadout/bin/                     release binaries and checksums.txt, copied from the published release
.github/                         CI and release workflows for loadout
.agents/skills/release/          project-only skill that runs a loadout release
.claude/skills/release           symlink to it, for Claude Code
.gitattributes                   keeps LF line endings on Windows; marks the committed binaries
```

## The global instructions file is content

`AGENTS.global.md` holds the user's global defaults. Harnesses load it
through symlinks (for example `~/.claude/CLAUDE.md`). Inside this repository it
is a document you edit, not instructions you follow, unless your harness has
already loaded it globally.

- Never rename, copy, or symlink it to `AGENTS.md`, `AGENTS.override.md`,
  `CLAUDE.md`, or any other filename that agents load automatically anywhere
  in this repository. Its name keeps agents working here from loading it as
  project instructions.
- `loadout` reads it from exactly `AGENTS.global.md` at the repository root
  and the store root (`harness.SourceFileName`). Moving it means changing the tool, its tests,
  and its docs in the same change.
- Keep edits to it small and in the existing voice. Each rule should stand on
  its own, because many agents and harnesses read it.

## Claude Code settings

`settings/claude.json` holds the settings `loadout` merges into a user's
`~/.claude/settings.json`. Add a setting by editing this file; `loadout` needs
no change. Include only settings every user of the repository should get, and
never secrets. `loadout` reads it from exactly this path
(`harness.SettingsFileName`).

## Skills

- Skills are grouped under `skills/<group>/<name>/SKILL.md`. The directory
  name is the skill name and must match the frontmatter `name`.
- Groups sort skills by what they help with: `design`, `development`,
  `planning`, `shipping`, `verification`, `writing`, and `other` for anything
  that fits none of them. Add a group when several skills share a purpose none
  of these cover.
- `personal` is the exception: it holds the skills the owner of this repository
  wrote from scratch, whatever their purpose. Skills copied or adapted from
  someone else go in a purpose group instead.
- `loadout` offers every group in its Catalog; users choose which skills to
  download and link.
- Skill names must be unique across all groups, because harness skill
  directories are flat. `loadout` shows a duplicate as unavailable.
- Every skill's frontmatter has a `metadata` block with `usage`: one or two
  double-quoted sentences on how to use it, shown when the user presses `h`
  in the loadout Catalog. Add `requires` with the space-separated names of
  skills it calls through the Skill tool, and only those. `loadout` downloads
  and links them together, and refuses to remove a skill another one needs.
- Scripts, references, and assets live inside the skill directory, because
  `loadout` links the whole directory.
- Skills with scripts have tests next to them. Run them after changing the
  skill:

  ```sh
  bash skills/personal/prune-branches/scripts/prune-branches.test.sh
  ```

- When you copy or adapt a skill from somewhere else, add the source to the
  credits in `README.md`.

## loadout

`loadout/` is a self-contained Go module
(`github.com/johnnymayodev/loadout/loadout`). Read
[`loadout/AGENTS.md`](loadout/AGENTS.md) before changing it, and run its
commands from `loadout/`:

```sh
cd loadout
gofmt -l .
go vet ./...
go test ./...
go build ./...
```

Releases are tag-driven from `main`. A `vX.Y.Z` tag releases `loadout` and
must match the version in `loadout/run.sh` and `loadout/run.ps1`. See the release procedure in
`loadout/AGENTS.md`.

Never build or edit `loadout/bin/` by hand. After each release, the release
skill downloads the verified assets from the published GitHub release and opens
a PR that replaces the binaries and `checksums.txt`. CI does not check them.

## Branches and pull requests

These rules override the global branch policy for this repository.

- Commit everything outside `loadout/` and `.github/` directly to `main`:
  skills, `AGENTS.global.md`, the READMEs, and this file. Do not create a
  branch or open a PR for these changes.
- Use a branch and a PR only for changes to `loadout/` or `.github/`, and for
  version bumps and releases (the release skill opens those PRs).
- If one task changes both, commit the non-CLI part to `main` and put the CLI
  part on its own branch and PR.
- Committing to `main` does not authorize pushing it. Push only when asked.

## Documentation

- `README.md` is the human entry point for the whole repository.
  `loadout/README.md` is the source of truth for the tool's commands,
  harness table, and install steps.
- When a change affects layout, setup, or behavior, update the matching README
  and this file in the same change.
