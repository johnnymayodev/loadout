---
name: correct
description: "Find the mistakes agents keep repeating in this repo and make each one impossible. Supports read-only audit runs (for daily/weekly checks logged to .agents/scratch/) and interactive fix passes that condense findings and enforce them at the highest level that works (architecture, types, lint/CI, tests, docs last). Use for /correct, /correct audit, or after repeating a correction."
disable-model-invocation: true
metadata:
  usage: "Run /correct to find mistakes agents keep repeating in this repo and make each one impossible with checks or structure. Ask for an audit run to get a report without changes."
---

# Correct

The user keeps correcting agents in this repo for the same mistakes. Change the repo so the next agent can't make them.

Assume every contributor is an agent that sees only the files it opened, copies the nearest example, and takes the shortest path that compiles. Design the repo so a change that looks right from one file is right for the whole repo.

## Modes

- **Audit** (`/correct audit`, or scheduled daily/weekly runs): read-only against repo code. Mine evidence since the last audit entry (or recent history on the first run), condense recurring issues into classes and single-occurrence watch items, and update `.agents/scratch/correct-log.md`. Ensure `.agents/scratch/.gitignore` contains `*`; never commit the scratch log.
- **Fix** (default `/correct`, or `/correct fix`): read `.agents/scratch/correct-log.md` if present, mine any newer history since its last entry, condense and rank the classes, propose enforcements, then implement the approved fixes on a branch.

## 1. Find the mistake classes

Read recent commits and reverts, GitHub PR review threads (`gh`), the repo's `AGENTS.md`, and comments that explain workarounds. Leave comment-stated rules and lint suppressions (`eslint-disable`, `@ts-expect-error`, and similar) to `/no-comments`; note any you spot instead of duplicating its pass.

Group mistakes into classes. A class counts once it has happened twice. In **audit** mode, record single occurrences under a `Watch` section in `.agents/scratch/correct-log.md` so later runs can promote them to a class, then stop and report what was logged or promoted.

## 2. Pick the highest level that works

1. **Eliminate it with architecture.** Give each piece of state one owner and each task one supported way. Hide internals so the wrong import fails. Replace hand-synced lists with one source of truth. Delete old ways and dead code an agent would copy. If the redesign is large or spans multiple modules, propose handing it off to `/architect` or `/build-a-plan` instead of refactoring inline.
2. **Enforce it with types, lint, or CI.** Use types so the bad state can't be written. If bad code still compiles, add a rule to the project's existing linter or CI check whose error names the file, type, or function to use instead. If the pattern is already common, fail only when a change adds more. Ask before adding a new project dependency.
3. **Test the behavior.** Fix or delete any test that still passes when the behavior it checks breaks, or that fails when only the internals change.
4. **Write docs or agent rules last, only for judgment calls.** Nothing fails when an agent skips them.

## 3. Propose before editing

Before changing repo files in **fix** mode, list each class with its evidence (commits, PR comments, files), the chosen level, why a higher level won't work, and the exact fix or check you plan to add. Wait for approval on which classes to fix now, defer, or hand off. Unattended fix runs need approval given up front.

## 4. Fix, prove, and commit

If on `main`, create a branch following the repo's branch naming convention or `chore/correct-<short-slug>`.

Fix the approved classes, one commit each, following the repo's commit convention (or conventional commits). Prove each new check fails on a real past mistake, then passes on the fixed repo. Run the same command locally and in CI. Exceptions go on the offending line with a reason, an expiry date, and a human's approval.

Mark resolved classes in `.agents/scratch/correct-log.md` (or prune them) once fixed.

## 5. Keep the rule table

Keep a table in the repo's `AGENTS.md` (never in global agent instructions) pairing each rule with what enforces it. When the user corrects you in-session, fix the mistake and add the rule. If the rule was already there and nothing enforces it, that's a repeat, so upgrade it to the highest level that works in the same change. Drop a rule once its mistake can no longer happen.

## Report

- State the outcome: `clean`, `logged`, `changed`, or `blocked`.
- List each class with its evidence, the level you picked, why a higher level didn't work, and proof that each new check catches the mistake.
- Note any items deferred or handed off to `/architect`, `/build-a-plan`, or `/no-comments`.
- For `changed`, offer to push and open a PR (for example with `/pull-requesting` or `/half-send`), unless the user already asked to open one.
