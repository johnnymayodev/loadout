# Loadout

My AI coding agent setup in one place: global instructions, shared skills, and
the tool that links them into every harness.

| Path                                       | What it is                                                                  |
| ------------------------------------------ | --------------------------------------------------------------------------- |
| [`AGENTS.global.md`](AGENTS.global.md)     | My global instructions for every agent and harness                          |
| [`settings/claude.json`](settings/claude.json) | Claude Code settings that `loadout` adds to `~/.claude/settings.json` |
| [`skills/`](skills)                        | Skills grouped by purpose (`planning`, `development`, `shipping`, ...), plus my own in `personal`, one `<group>/<name>/SKILL.md` each |
| [`loadout/`](loadout)                      | Go CLI/TUI that downloads the instructions and skills and symlinks them into each harness |
| [`AGENTS.md`](AGENTS.md)                   | Instructions for agents working on this repository                         |

The global instructions are deliberately not named `AGENTS.md`, so agents
working in this repository don't load them as project instructions.

This repository merges the former `AGENTS.md`, `SKILLS.md`, and
`Global-AGENTS.md` repositories, with their history.

## Setup

Run `loadout`. No install and no Go:

```sh
curl -fsSL https://raw.githubusercontent.com/johnnymayodev/loadout/main/loadout/run.sh | bash
```

On Windows, run it in PowerShell:

```powershell
irm https://raw.githubusercontent.com/johnnymayodev/loadout/main/loadout/run.ps1 | iex
```

It opens on the **Catalog** tab, which lists `AGENTS.global.md`,
`settings/claude.json`, and every skill in this repository. Turn items on to
download them into your store (`~/.loadout`), then turn them on per harness in
the **Harnesses** tab. The Catalog marks items with newer content in the
repository; update them there. The **Settings** tab changes the store path or
reads from a fork.

Or work from a clone. Keep it anywhere except the store path:

```sh
git clone https://github.com/johnnymayodev/loadout.git
```

```sh
cd loadout
```

```sh
./loadout/run.sh
```

In PowerShell, that last step is
`powershell -ExecutionPolicy Bypass -File loadout\run.ps1`.

From a clone, `run.sh` runs the committed binary for your machine with no
network, and the Catalog reads items from the clone. After a `git pull`,
update the changed items in the Catalog.

See [`loadout/README.md`](loadout/README.md) for installation,
commands, the config file, and supported harnesses.

### Without loadout

- **Instructions:** copy `AGENTS.global.md` to wherever your harness
  reads global instructions (for example `~/.claude/CLAUDE.md` or
  `~/.codex/AGENTS.md`). To use the defaults in one project, append the file to
  that project's `AGENTS.md`.
- **Claude Code settings:** add the keys in `settings/claude.json` to your
  `~/.claude/settings.json`.
- **Skills:** copy any `skills/<group>/<name>` directory into your harness's skills
  directory.

## Credits

Some skills are copies or adaptations from these sources:

- [tstack](https://github.com/t3dotgg/tstack) by [Theo Browne - t3dotgg](https://github.com/t3dotgg)
- [i-have-adhd](https://github.com/ayghri/i-have-adhd) by [Ayoub Ghriss - ayghri](https://github.com/ayghri)
- [andrej-karpathy-skills](https://github.com/multica-ai/andrej-karpathy-skills) by [multica-ai](https://github.com/multica-ai)
- [pstack](https://github.com/cursor/plugins/tree/main/pstack) by [Lauren Tan - poteto](https://github.com/poteto)
- [humanizer](https://github.com/blader/humanizer) by [blader](https://github.com/blader)
- [skills](https://github.com/mattpocock/skills) by [Matt Pocock - mattpocock](https://github.com/mattpocock)
- [frontend-design](https://github.com/anthropics/skills/tree/main/skills/frontend-design) by [Anthropic](https://github.com/anthropics)
- [taste-skill](https://github.com/Leonxlnx/taste-skill) by [Leonxlnx](https://github.com/Leonxlnx)
- [blood](https://github.com/anomalyco/blood) by [anomalyco](https://github.com/anomalyco)

## License

Licensed under the Apache License 2.0. See [LICENSE](LICENSE).
