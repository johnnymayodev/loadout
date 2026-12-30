# Security policy

## Supported versions

Only the latest `v0.x` release is supported. Every `v0.x` tag is published as a
prerelease by policy, so fixes land in a new version rather than in a backport.

## Reporting a vulnerability

Report privately through GitHub security advisories: open the repository's
**Security** tab and choose **Report a vulnerability**. Please do not open a
public issue first. No email address or other private contact channel is
published.

This is a small project without a bug-bounty, CVE, or disclosure-SLA program.
Reports are handled on a best-effort basis.

## Trust model

- **Checksums are integrity checks, not signatures.** `run.sh` verifies the
  downloaded `loadout-<target>` against the matching
  `checksums-<target>.txt` from the same GitHub release before running the
  binary. Both files come from the same source, and the cached checksum sits
  next to the cached binary, so whoever can replace one can usually replace the
  other.
- **Artifact attestations bind assets to this repository.** The release
  workflow attests the five binaries, the five checksum files, and the staged
  `run.sh` and `run.ps1`, tying them to the release workflow and the tagged commit. Verify
  with `gh attestation verify <asset> --repo johnnymayodev/loadout`;
  see [Releases and security](README.md#releases-and-security). Releases published before
  attestations were added, and older releases without a `run.sh` asset, have no
  attestation.
- **Committed binaries are trusted as the checkout is.** From a checkout,
  `run.sh` verifies `bin/loadout-<target>` against `bin/checksums.txt`
  from the same commit. That catches corruption and a binary changed without
  its checksum, not a commit that changes both. The release workflow writes
  both files from the attested release assets, so `gh attestation verify`
  works on a committed binary too.
- **The cache is a local-user boundary.** `run.sh` forces the per-version cache
  directory `0700`, the cached binary `0700`, and the cached checksum file
  `0600`, and rejects symlinked cache entries and group- or world-writable
  managed directories. That protects against other local users, not against a
  compromised account: anything running as you can replace the cached pair.
  `run.ps1` caches under `%LOCALAPPDATA%`, which is private to the user by
  default, and does not change its permissions.
- **The Windows binary is not code-signed.** SmartScreen and antivirus software
  may flag it. Its attestation and checksum are the way to verify it.
- **`main/run.sh` and `main/run.ps1` are mutable.** The convenience install command executes
  whatever script is on `main` at that moment, before any asset is verified.
  Pinning a tag or commit SHA in the URL is stronger, and verifying the
  attestation of a release-asset `run.sh` before running it is stronger still.
  Tags can be moved by someone with repository write access, so use a commit
  SHA when the exact script matters.

## Scope

- **Path traversal and symlinks.** Skill names must be one plain path
  component; absolute names, `/`, `\`, `.`, `..`, and control characters are
  rejected for `skills link` and `skills unlink`, for store manifest item
  IDs, and for catalog skill directories. In harness locations, the tool only
  creates symlinks and removes or repoints symlinks into its store; it never
  overwrites an existing file, directory, or unrelated symlink. The one
  exception is `~/.claude/settings.json`, which it edits in place (see below).
  Each
  destination is re-checked immediately before it is changed. That check is not
  atomic with the change, so a concurrent replacement in the gap is not
  prevented.
- **Claude Code settings.** `settings/claude.json` from the source is merged into
  `~/.claude/settings.json`, and settings can include hooks and permissions that
  let Claude Code run commands. The review lists every value before a link or a
  Catalog update; `loadout sync` applies what is already in the store without
  asking. Existing values that loadout did not add are only replaced with
  `--replace`. The file is staged beside the original, keeps its permissions,
  and is renamed into place only if the original is unchanged since the review.
  As above, that check is not atomic with the rename.
- **Terminal output.** Unprintable characters in settings are escaped before
  they are shown. Skill directory names containing control characters are
  rejected at discovery, so they cannot inject escape sequences into the
  plain-text tables, the TUI, or error messages.
- **Downloads and cache.** Downloads are HTTPS-only (in `run.sh`,
  `--proto '=https'` with redirects restricted to `https`), come from this repository's release URLs,
  and are verified against the SHA-256 checksum before the binary is executed.
  A mismatch aborts the run.
- **Repository tarballs.** The catalog downloads one tarball over HTTPS from
  `codeload.github.com` and reads it in memory. Entries outside the single
  top-level directory, absolute or `..` paths, and links or special files
  among the kept `AGENTS.global.md`, `settings/claude.json`, and `skills/` are
  rejected; the stream,
  the kept bytes, and each file are size-capped. Items are staged in the store
  and hash-checked before they are renamed into place, and only items listed
  in the store manifest are ever overwritten or deleted.
- **Platforms.** macOS and Linux on x64 and arm64, and Windows on x64 (Arm
  through emulation), are supported. The static Linux binaries also run on musl
  systems, and WSL uses the Linux assets.
