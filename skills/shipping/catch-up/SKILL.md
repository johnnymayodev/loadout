---
name: catch-up
description: Trigger this if the user says 'catch up' or 'catch me up'.
disable-model-invocation: true
metadata:
  usage: "Run /catch-up on an old thread to drop and settle obsolete work, or rebase and get a quick ELI5 of where it stands."
---

# Catch Up

Get the user back into flow on an old thread with minimal cognitive load, or
clear it out if the work is no longer needed.

A "catch up" request authorizes closing this thread's own open PR(s), rebasing 
this thread's branch onto the latest base and pushing with `--force-with-lease`, 
cleaning up task-started resources, and settling on Drop. Never merge a PR, or 
merge or push directly to `main` or a production branch, without explicitly
asking the user first.

## 1. Check if the work is still needed

Fetch latest `origin` and verify against live GitHub and the current default
branch:

- Was this thread's PR already merged or closed?
- Does the problem still exist on the default branch (not already fixed,
  removed, or obsoleted by newer architecture)?
- Does another branch or PR already supersede this work?
- Is it still significant enough to deserve the user's attention?

Choose **DROP** only when the evidence is clear. Choose **CONTINUE** when the
work is still needed or when dropping is a borderline call.

## 2A. DROP — close, clean up, settle

1. **Close:** Close this thread's open PR(s) silently (no PR comment).
2. **Clean up:** Stop task-started processes and resources (dev servers,
   watchers, tunnels, preview processes, temp databases, simulators) strictly 
   by recorded handle (task ID, PID after checking its command line, DB name) 
   — never by port, process name, or pattern. Leave shared data, unhandled 
   items, and user-owned dirty worktree files untouched and note them. In T3 
   Code, call `unwatch_pull_request` if watching.
3. **Settle:** If every close succeeded, call `t3_thread_organize` with
   `settle` as your last tool call when in T3 Code, then send a brief receipt
   stating why the work was dropped. On any failure, report the blocker and
   leave the thread unsettled.

## 2B. CONTINUE — modernize and ELI5 (Explain Like I'm 5)

1. **Modernize:**
   - Check base-branch changes since divergence for conceptual conflicts
     (changed APIs, invariants, or deleted/moved paths) — a clean rebase does
     not prove the implementation still fits.
   - If the goal still holds but the implementation no longer fits, stop before
     pushing and note the smallest credible rewrite in the ELI5.
   - Otherwise rebase onto the freshly fetched base (use a disposable worktree
     if the active one has uncommitted user edits, and remove that disposable
     worktree when done), verify intent with `git range-diff`, run focused
     checks for the touched area, and push the feature branch with
     `--force-with-lease` against the pre-rebase head SHA.
   - With no PR yet, rebase a clean local feature branch onto latest base and
     leave dirty edits untouched.
2. **ELI5:** Leave the thread unsettled and summarize in plain English so the
   user can scan it in 15 seconds (no commit logs or diff play-by-play):
   - **What this is:** one sentence on the problem and why it still matters.
   - **Where it's at:** PR link (if any), what's built, rebase/rework status,
     and live CI/mergeability state.
   - **What's left:** 1–3 bullets on actual blockers or remaining work.
   - **Next step:** one concrete action or single decision, recommendation
     first.
