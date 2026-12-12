---
name: prune-branches
description: Safely delete merged branches, and branches with no commits of their own, locally and on the remote, and remove the worktrees that hold them, while keeping long-lived branches (main, dev, staging, production, release/*, and similar). Use when asked to prune, clean up, or delete old, stale, or merged branches or worktrees.
disable-model-invocation: true
metadata:
  usage: "Run /prune-branches to clean up branches. It deletes merged and empty branches locally and on the remote, with their worktrees, and keeps long-lived ones like main."
---

# Prune Branches

Use `scripts/prune-branches` from this skill's directory (use its absolute path) and run it from inside the target repo. Do not delete branches or worktrees with hand-written `git branch -D`, `git push --delete`, or `git worktree remove` loops. The script holds the safety rules.

## Steps

1. Run the dry run: `prune-branches`. It fetches with `--prune` and prints a plan without deleting anything.
2. Show the user the `DELETE` and `SKIP` rows (branches and worktrees), plus the summary line.
3. Get the user's confirmation before step 4. Deleting a remote branch affects everyone using the repo, so approval from an earlier run does not carry over.
4. Run `prune-branches --apply`.
5. Report what was deleted, and tell the user that restore commands were appended to `.git/prune-branches.log`.

Use `--local` or `--remote` to prune only one side (worktrees count as local), `--remote-name <name>` for a remote other than `origin`, and `--no-gh` when GitHub isn't available. With `--no-gh`, squash-merged branches are skipped.

## What it deletes

A branch is deleted only if one of these is true:

- A merged GitHub PR's head commit is exactly the branch's tip. This covers squash and rebase merges.
- The branch's tip was merged into the default branch through a merge commit.
- The branch has no commits of its own: its tip is already on the default branch's history. This covers new branches that were never committed to and fast-forward merges.

Everything else is kept or skipped:

- **Long-lived names, always kept.** `main`, `master`, `trunk`, `dev`, `develop`, `development`, `staging`, `stage`, `production`, `prod`, `live`, `release`, `stable`, `lts`, `qa`, `uat`, `preview`, `canary`, `nightly`, and variants such as `release/1.2`, `staging-eu`, `prod_us`. Also `test`, `sandbox`, `demo`, `env/*`, `deploy/*`, `support/*`, `gh-pages`, names ending in `-stable`, `-lts`, `-release`, `-prod`, `-staging`, and version names such as `v2`, `1.x`, `2.3`.
- **The default branch**, branches protected on GitHub, and the base branch of any open PR (deleting a base closes stacked PRs).
- **Branches with an open PR**, the current branch, and branches checked out in the main worktree or in a locked worktree.
- **Branches whose remote was deleted but whose merge can't be confirmed.**
- **Remote deletions are skipped entirely when GitHub PR data can't be read**, unless `--no-gh` is passed. Without that data the script can't rule out open PRs.

Remote deletes use `--force-with-lease`, so a branch someone pushed to after the plan was made is not deleted.

To protect more names in one repo: `git config --add branch-prune.protect '<glob>'` (for example `'client/*'`).

## Worktrees

Worktree pruning runs with every local prune:

- **A linked worktree whose branch would be deleted is removed with it**, including a worktree on a branch with no commits of its own, if the worktree has no uncommitted or untracked changes. If it has changes, the branch is skipped and the worktree is left alone.
- **Entries whose folder is already gone** are cleared with `git worktree prune`, unless they are locked.
- The main worktree, locked worktrees, and detached-HEAD worktrees are never removed.

Worktrees are removed without `--force`, so one that gains changes after the plan was made is not removed, and its branch is not deleted.

## Never

- Never delete a protected or skipped branch through another route to finish the job. If the user explicitly asks to delete a specific one, confirm that branch by name, then use plain `git` for that one branch only.
- Never pass `--apply` without showing the user the dry-run plan first.

## Restore

Each `--apply` run appends one command per deleted branch to `.git/prune-branches.log`:

- Local: `git branch <name> <sha>`
- Remote: `git push origin <sha>:refs/heads/<name>`
- Worktree: `git worktree add <path> <name>`, run after the branch is restored. Ignored files in a removed worktree are not restored.
