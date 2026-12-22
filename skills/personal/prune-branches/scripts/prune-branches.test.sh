#!/usr/bin/env bash
set -euo pipefail

script="$(cd "$(dirname "$0")" && pwd)/prune-branches"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

export GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_NOSYSTEM=1
export GIT_AUTHOR_NAME=test GIT_AUTHOR_EMAIL=test@example.com
export GIT_COMMITTER_NAME=test GIT_COMMITTER_EMAIL=test@example.com

fails=0
pass() { printf 'ok   %s\n' "$1"; }
fail() { printf 'FAIL %s\n' "$1"; fails=$((fails + 1)); }
check() { if eval "$2"; then pass "$1"; else fail "$1"; fi; }

for name in production prod dev develop staging staging-eu release/1.0 release-2.1 \
            main master qa uat 1.x-stable v2.1 test env/eu hotfix-prod gh-pages; do
  check "protected: $name" "'$script' --is-protected '$name'"
done
for name in feature/dev-tools fix-prod-bug devops feature/release-notes test-login mainline; do
  check "not protected: $name" "! '$script' --is-protected '$name'"
done

git init --quiet --bare -b main "$work/remote.git"
git clone --quiet "$work/remote.git" "$work/repo" 2>/dev/null
cd "$work/repo"
git commit --quiet --allow-empty -m init
git push --quiet origin main

merged_branch() {
  git switch --quiet -c "$1" main
  git commit --quiet --allow-empty -m "$1"
  git push --quiet origin "$1"
  git switch --quiet main
  git merge --quiet --no-ff -m "merge $1" "$1"
}

for b in feature/merged production dev release/1.0 staging-eu keep/me \
         feature/wt-merged feature/wt-dirty feature/wt-locked; do merged_branch "$b"; done
git push --quiet origin main
git config --add branch-prune.protect 'keep/*'

git worktree add --quiet "$work/wt-merged" feature/wt-merged
git worktree add --quiet "$work/wt-dirty" feature/wt-dirty
touch "$work/wt-dirty/untracked"
git worktree add --quiet --lock "$work/wt-locked" feature/wt-locked
git worktree add --quiet -b feature/wt-stale "$work/wt-stale" main
git worktree add --quiet -b feature/wt-empty "$work/wt-empty" main
git worktree add --quiet -b feature/wt-empty-dirty "$work/wt-empty-dirty" main
touch "$work/wt-empty-dirty/untracked"
rm -rf "$work/wt-stale"

git switch --quiet -c feature/active main
git commit --quiet --allow-empty -m active
git push --quiet origin feature/active

git switch --quiet -c feature/fresh main
git push --quiet origin feature/fresh

git switch --quiet -c feature/gone main
git commit --quiet --allow-empty -m gone
git push --quiet -u origin feature/gone
git push --quiet origin --delete feature/gone

git switch --quiet main
git remote set-head origin --auto >/dev/null

before=$(git for-each-ref --format='%(refname) %(objectname)' refs/heads; git ls-remote origin)
plan=$("$script" --no-gh)
after=$(git for-each-ref --format='%(refname) %(objectname)' refs/heads; git ls-remote origin)

has() { printf '%s\n' "$plan" | grep -Eq "$1"; }
check "dry run changes nothing" '[ "$before" = "$after" ]'
check "plan: delete local merged" 'has "^DELETE +local +feature/merged "'
check "plan: delete remote merged" 'has "^DELETE +remote +origin/feature/merged "'
check "plan: delete remote fresh branch" 'has "^DELETE +remote +origin/feature/fresh +no commits of its own"'
check "plan: delete local fresh branch" 'has "^DELETE +local +feature/fresh +no commits of its own"'
check "plan: remove empty worktree" 'has "^DELETE +worktree +.*/wt-empty +holds feature/wt-empty$"'
check "plan: skip dirty empty worktree" 'has "^SKIP +local +feature/wt-empty-dirty .*uncommitted changes"'
check "plan: skip gone unmerged" 'has "^SKIP +local +feature/gone "'
check "plan: keep current branch" 'has "^KEEP +local +main +current branch"'
for b in production dev release/1.0 staging-eu keep/me; do
  check "plan: keep remote $b" "has '^KEEP +remote +origin/$b +protected name'"
done
check "plan: active not deleted" '! has "feature/active"'
check "plan: remove merged worktree" 'has "^DELETE +worktree +.*/wt-merged +holds feature/wt-merged"'
check "plan: delete merged worktree branch" 'has "^DELETE +local +feature/wt-merged "'
check "plan: skip dirty worktree" 'has "^SKIP +local +feature/wt-dirty .*uncommitted changes"'
check "plan: keep locked worktree" 'has "^KEEP +local +feature/wt-locked +checked out in a locked worktree"'
check "plan: prune stale worktree" 'has "^DELETE +worktree +.*/wt-stale +folder is gone"'
check "plan: worktrees counted" 'has "and 3 worktrees\.$"'

"$script" --no-gh --apply >/dev/null
remote_refs=$(git ls-remote --heads origin | sed 's|.*refs/heads/||')
local_refs=$(git for-each-ref --format='%(refname:short)' refs/heads)
in_remote() { printf '%s\n' "$remote_refs" | grep -Fxq "$1"; }
in_local() { printf '%s\n' "$local_refs" | grep -Fxq "$1"; }

check "apply: remote merged deleted" '! in_remote feature/merged'
check "apply: local merged deleted" '! in_local feature/merged'
check "apply: remote fresh branch deleted" '! in_remote feature/fresh'
check "apply: local fresh branch deleted" '! in_local feature/fresh'
for b in main production dev release/1.0 staging-eu keep/me feature/active; do
  check "apply: remote $b kept" "in_remote '$b'"
done
check "apply: local gone branch kept" 'in_local feature/gone'
check "apply: restore log written" 'grep -q "refs/heads/feature/merged" .git/prune-branches.log'
worktrees=$(git worktree list --porcelain)
check "apply: merged worktree removed" '[ ! -d "$work/wt-merged" ] && ! in_local feature/wt-merged'
check "apply: dirty worktree kept" '[ -f "$work/wt-dirty/untracked" ] && in_local feature/wt-dirty'
check "apply: locked worktree kept" '[ -d "$work/wt-locked" ] && in_local feature/wt-locked'
check "apply: empty worktree removed" '[ ! -d "$work/wt-empty" ] && ! in_local feature/wt-empty'
check "apply: dirty empty worktree kept" '[ -f "$work/wt-empty-dirty/untracked" ] && in_local feature/wt-empty-dirty'
check "apply: stale worktree pruned" '! printf "%s\n" "$worktrees" | grep -q wt-stale'
check "apply: worktree restore logged" 'grep -q "^git worktree add .*wt-merged feature/wt-merged$" .git/prune-branches.log'

git switch --quiet -c feature/race main
git commit --quiet --allow-empty -m race
git push --quiet origin feature/race
git switch --quiet main
git merge --quiet --no-ff -m "merge race" feature/race
git push --quiet origin main
git branch -D --quiet feature/race
git clone --quiet "$work/remote.git" "$work/other" 2>/dev/null
(cd "$work/other" && git switch --quiet feature/race && git commit --quiet --allow-empty -m late && git push --quiet origin feature/race)
"$script" --no-gh --remote --apply >/dev/null
check "apply: branch pushed to after merge is kept" 'git ls-remote --heads origin feature/race | grep -q .'

printf '\n%s failed\n' "$fails"
[ $fails = 0 ]
