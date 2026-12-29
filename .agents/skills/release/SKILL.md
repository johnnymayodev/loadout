---
name: release
description: Release the next version of loadout end to end. Picks the version from the changes since the last tag, bumps run.sh and run.ps1 through a release PR, merges it, pushes the tag, and merges the binaries PR. Use when the user says "release the next version", "cut a release", "ship a release", or "release vX.Y.Z".
disable-model-invocation: true
---

# Release loadout

The release procedure in `loadout/AGENTS.md` (section "Releases") is the source
of truth. This skill runs it from start to finish without stopping, apart from
the version check in step 2 and any failure.

When the user asks for a release, they are approving this whole run: merging
the release PR and the binaries PR into `main`, and pushing the version tag.
That approval covers only this one release. Don't merge anything else, don't
force-push, and don't rewrite history.

## 1. Preflight

- `git fetch origin --tags`. The current branch must be `main` and match
  `origin/main` (`git status -sb`). If there are local changes or commits,
  stop and ask; don't stash them or commit them for the user.
- `gh auth status` must pass.
- The last release is `git tag --list 'v*' --sort=-v:refname | head -1`. Make
  sure `version=` in `loadout/run.sh` and `$version` in `loadout/run.ps1` equal
  that tag without its `v`. If either
  doesn't, an earlier release was left unfinished. Stop and report it.
- No `release/v*` PR or `chore/loadout-v*-binaries` PR may be open
  (`gh pr list --state open`). If one is, stop and report it.
- Run the module checks from `loadout/`: `gofmt -l .` (it must print
  nothing), `go vet ./...`, `go test ./...`, and `go build ./...`.

## 2. Choose the version

Read what changed since the last tag:

```sh
git log --no-merges --format='%h %s%n%b' <last-tag>..origin/main -- loadout ':!loadout/bin'
git diff --stat <last-tag>..origin/main -- loadout ':!loadout/bin'
```

Only changes under `loadout/` count, not counting `loadout/bin/`. Skills and
`AGENTS.global.md` reach users from `main` without a release. If nothing
under `loadout/` has changed, say so and stop: there is nothing to release.

Read each commit's subject and diff; don't trust the prefix alone. While the
major version is 0:

| Change in the range | Bump |
| --- | --- |
| Breaking: `!` or `BREAKING CHANGE`, renamed or removed commands or flags, a changed exit code, a changed store, config, or manifest format, or a moved store, config, or cache path | minor |
| A new user-visible feature: a command, flag, key, tab, or harness | minor |
| Only fixes, performance work, refactors, docs, tests, CI, or dependency bumps | patch |

From 1.0.0 on, breaking changes bump the major version, features bump the
minor, and everything else bumps the patch. Never go to 1.0.0 unless the
user asks for it.

Ask before you continue if any of these is true:

- A commit could reasonably count in two rows of the table.
- The bump would be major, or would reach 1.0.0.
- The range mixes many changes and you aren't sure which one decides the bump.

Ask with the harness's question tool when it has one. Offer the version you
picked as the first, recommended option and the other plausible bump as the
second, each with a one-line reason. When the choice is clear, don't ask:
state the version and a one-line reason, then continue.

## 3. Release PR

From an up-to-date `main`:

```sh
git switch -c release/vX.Y.Z
# set version=X.Y.Z in loadout/run.sh and $version = 'X.Y.Z' in
# loadout/run.ps1 (no v prefix); change nothing else
git commit -am "build(release): bump the pinned run.sh version to X.Y.Z"
git push -u origin release/vX.Y.Z
```

Open a real PR (not a draft) to `main`. Use the commit subject as its title.
The body is a short list of the user-visible changes going into this release.
Wait for every check to pass. Use the harness's PR-watching tool if it has
one; otherwise run `gh pr checks <n> --watch`. If a check fails, stop and
report it. Don't retry by changing code.

Merge with a merge commit, the way this repository merges:
`gh pr merge <n> --merge --delete-branch`.

## 4. Tag

```sh
git switch main && git pull --ff-only origin main
git tag vX.Y.Z            # lightweight, on the merged commit
git push origin vX.Y.Z
```

Before you push, check that the tag's commit is on `origin/main` and that
`loadout/run.sh` at that commit says `version=X.Y.Z`.

## 5. Release workflow

Find the Release run for the tag
(`gh run list --workflow release.yml --limit 5`) and wait for it:
`gh run watch <id> --exit-status`. If it fails, stop and report the failing
job. Leave the pushed tag and any draft release alone. Then check that
`gh release view vX.Y.Z --json assets,isDraft` lists the five
`loadout-<target>` binaries (`.exe` for Windows), the five
`checksums-<target>.txt` files, `run.sh`, and `run.ps1`, and that `isDraft` is false.

## 6. Binaries PR

Download the verified binaries from the published `vX.Y.Z` GitHub release into
`loadout/bin/` on a `chore/loadout-vX.Y.Z-binaries` branch from `main`, and open
the PR under your GitHub account so CI runs automatically without needing
maintainer approval:

```sh
git switch main && git pull --ff-only origin main
git switch -c chore/loadout-vX.Y.Z-binaries

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
gh release download vX.Y.Z -D "$tmp" \
  -p 'loadout-*' -p 'checksums-*.txt'

mkdir -p loadout/bin
: > loadout/bin/checksums.txt
if command -v sha256sum >/dev/null 2>&1; then
  verify() { sha256sum --strict -c "$1"; }
else
  verify() { shasum -a 256 --strict -c "$1"; }
fi
for target in darwin-arm64 darwin-x64 linux-arm64 linux-x64 windows-x64; do
  (cd "$tmp" && verify "checksums-$target.txt")
  asset="loadout-$target"
  case "$target" in windows-*) asset="$asset.exe" ;; esac
  cp "$tmp/$asset" loadout/bin/
  chmod 0755 "loadout/bin/$asset"
  cat "$tmp/checksums-$target.txt" >> loadout/bin/checksums.txt
done
(cd loadout/bin && verify checksums.txt)

git add loadout/bin
git commit -m "chore(loadout): commit vX.Y.Z binaries"
git push -u origin chore/loadout-vX.Y.Z-binaries
```

Open a real PR (not a draft) to `main` titled
`chore(loadout): commit vX.Y.Z binaries`, noting that it commits the published
`vX.Y.Z` release binaries and `bin/checksums.txt` so checkouts run `loadout`
with no Go install and no network.

CI does not check `loadout/bin/`, so the `verify` calls above must have passed.
Wait for every CI check to pass. Use the
harness's PR-watching tool if it has one; otherwise run
`gh pr checks <n> --watch`. Then merge the PR the same way as in step 3.
Never build or edit `loadout/bin/` by hand — only copy verified assets from the
published GitHub release.

## 7. Report

Finish with `git switch main && git pull --ff-only origin main`. Then report
the version and the reason for it, the release URL, both merged PRs, and that
curl installs and `git pull` checkouts now run vX.Y.Z.
