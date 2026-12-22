---
name: plan-execution
description: Use when the user asks how to implement, execute, sequence, or split up an existing plan (usually a Markdown file in `.agents/plans/`) with coding agents, or says "plan execution". Read-only; returns a short report with an order-of-work visual, anything that blocks the plan, and a copy-ready agent prompt for each stage.
disable-model-invocation: true
metadata:
  usage: "Say 'plan execution' or ask how to carry out a plan in .agents/plans/. It returns the stages, any blockers, and a copy-ready agent prompt per stage."
---

# Plan Execution

Turn an existing plan into a short, read-only report that helps the user run it with coding agents.
Never edit implementation files or the plan itself. Offer plan fixes instead of making them.

## 1. Gather

1. Find the plan: the path the user gave, otherwise the newest incomplete plan in `.agents/plans/` (ignoring `archive/`). If
   it is still unclear, ask which plan.
2. Read the whole plan, the repo's `AGENTS.override.md`, `AGENTS.md`, and `CLAUDE.md` (and local variants),
   and the current branch and working tree (`git branch --show-current`, `git status --short`).
3. Check the plan's claims against the repo. Look only at what the plan depends on, such as: files and
   functions it says exist, declared dependencies, env vars, scripts and test commands, and tools its
   checks need (Docker, a database, Chromium). Do not survey the whole codebase.

## 2. Analyse

- **Parts and status**: use the plan's own ledger or step numbers, and keep its names and numbers.
- **Dependencies**: a part depends on another when it needs that part's output, or when both edit the
  same files (registries, entry points, schema, lockfile).
- **Order of work**: group parts into stages. Parts share a stage (run in parallel) only when their
  files don't overlap and any contract between them (types, routes, schema) is fixed by an earlier
  stage. Everything else is serial. Mark the stages that need a human check.
- **Branches/PRs**: suggest splitting when a part changes existing behaviour that users already rely on,
  or is risky enough to need its own review. Follow the repo's branch rules.
- **Blockers**, in two groups:
  - **Blocks the start**: open decisions or questions, unapproved or unpinned dependencies, a dirty tree
    or wrong branch, missing tools or access.
  - **Blocks a part, and isn't in the plan**: missing infrastructure or credentials, checks the agent
    can't run here, contradictions inside the plan, things the plan assumes exist but don't, decisions
    the plan leaves for later.
  Name the parts each blocker affects. Only list real blockers, verified in step 1.3. Label guesses as
  risks, not blockers.
- **Plan fixes**: at most five contradictions or gaps that different agents would each resolve
  differently. Name the plan section for each one.

## 3. Report

Keep it short and easy to scan. No preamble, no repeating the plan back.

1. **Verdict**: one line: `Ready to start`, `Ready after N fixes`, or `Blocked`, with the reason.
2. **Order of work** visual (see Output).
3. **Blockers**: two short lists (blocks the start / blocks a part). Write "None found" if empty.
4. **Human checkpoints**: where the user must decide, approve, or look at something, and when.
5. **Stage prompts**: one prompt for each stage, in order, each in its own fenced `text` block so it can be
   copied in one click. Put a heading above each block with the track and stage, for example
   `PR B · Stage 2 (parallel)`. Each prompt is at most 4 sentences, because the plan already holds the
   details. A prompt should:
   - name the plan path and the parts (`Implement Parts 1–4 of <plan path>`);
   - for a parallel stage, say to run each part in its own worktree or subagent, and list the files
     each part owns;
   - point to the plan's checks for those parts, and ask for the exact commands and results;
   - ask the agent to update the plan's ledger and stop before the stage's human check, if it has one; for the final stage (once all parts are complete), also tell it to move the plan file to `.agents/plans/archive/` (creating the directory if needed).

   Don't repeat things that are already in the plan or the repo's agent instructions. Example:

   ```text
   Implement Parts 5 and 6 of .agents/plans/2026-12-02-reports.md in parallel worktrees: Part 5 owns api/sync.ts and api/schedule.ts, Part 6 owns api/render/*. Write each part's tests from §4 first, then run its checks and report the exact commands and results. Mark both parts done in the ledger, with one line on any change from the plan. Don't commit.
   ```

   After the prompts, add up to 2 bullets on how to run them, for example: start each stage in a fresh
   session, and review and commit before starting the next stage.
6. **Plan fixes**: numbered, at most five.
7. End with one next step (for example: "I can make the plan fixes, then start Part 0"), following
   the user's global rules for ending a response.

## Output

### In T3 Code (`html_preview` / `html_render` are available)

Render the order of work, blockers, and checkpoints as one HTML visual:

1. Copy [template.html](template.html) to the session scratchpad and replace only the `DATA` object.
   Keep the rest of the template as it is.
2. `html_preview` the file (width 728), fix any console errors or overflow, then call `html_render` with the
   returned `contentHeight` and a title such as "Order of work: <plan name>".
3. Below the render, keep the markdown short: the stage prompts (as markdown code blocks, not inside
   the HTML), plan fixes, and the next step. Don't repeat what the visual already shows.

`DATA` fields:

- `title`, `verdict` (`ready` | `fixes` | `blocked`), `verdictText`
- `tracks`: one per branch/PR: `{ name, note, stages: [{ label, mode: "serial" | "parallel", gate?, parts: [{ id, name, files?, status?, blocked? }] }] }`.
  `status` is `done` | `todo` | `blocked`. `gate` is a short text for a human checkpoint after that stage.
- `blockers`: `{ start: [{ text, parts }], parts: [{ text, parts }] }`
- `checkpoints`: `[{ when, what }]`

### Anywhere else

Use a fenced ASCII diagram instead of HTML: one line per stage, `→` for serial, and `├─►` branches for
parallel parts, with `[human]` markers on stages that need a human check. Put everything else in short
markdown sections in the order above.
