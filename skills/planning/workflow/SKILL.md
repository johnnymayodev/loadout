---
name: workflow
description: "Recommend a workflow for building a feature in a project: which skills to run, in what order, and a copy-ready prompt for each step. Read-only; never implements anything."
disable-model-invocation: true
metadata:
  usage: "Run /workflow with a feature idea. It recommends which skills to run, in what order, with a prompt for each step, and changes nothing."
---

# Workflow

The user gives you a feature for the current project. Recommend the route from that idea to shipped
work: which skills to run, in what order, and the prompt for each step. Return a short, read-only
report in the same shape as `plan-execution`.

**Never implement anything.** Don't edit project files, write plans or specs, run the recommended
skills, or start their work. Reading the repo and the skills is the whole job.

## 1. Gather

1. Restate the feature in one line. If the request is too vague to route (you can't tell what it
   changes or roughly how big it is), ask one question before going on.
2. Read the repo's `AGENTS.override.md`, `AGENTS.md`, and `CLAUDE.md` (and local variants), the
   current branch and working tree (`git branch --show-current`, `git status --short`), and any
   existing work for this feature in `.agents/plans/` and `.agents/scratch/`.
3. Look only at the code the feature touches, enough to judge its size, risk, and whether it has UI,
   new state or logic, or depends on facts outside the repo. Do not survey the whole codebase.
4. List the skills available in this session. Only recommend skills that are available. Before you
   recommend a skill or say a step can be skipped, read that skill's `SKILL.md`: the map below is for
   orientation only.

## 2. Route

Size the feature first, because size picks the route:

- **Small and clear**: one session, no open decisions. Skip straight to **Build**.
- **Normal**: fits one session of thinking, but has decisions to make. Run the main flow.
- **Huge and foggy**: too big for one session, and the way there isn't visible yet. Start with
  `/wayfinder`, then join the main flow at **Spec** once the map is clear.

### The main flow

1. **Sharpen**: `/grill-with-docs` interviews the user and keeps `GLOSSARY.md` and ADRs up to date.
   Use `/grilling` only when there is no repo to write those into.
2. **Detours**, only when a question can't be settled in conversation:
   - `/prototype`: "does this logic feel right" or "what should this look like".
   - Research (no skill needed): a fact lives outside the repo (third-party API, docs). Prompt a
     background agent to read primary sources and save cited findings.
   - `/why`: the feature depends on why existing code works the way it does.
3. **Spec**: `/to-spec` turns the conversation into `.agents/scratch/<feature>/spec.md`. Skip it
   for features that need no hand-off document.
4. **Plan**: `/build-a-plan` writes a staged plan with a ledger to `.agents/plans/`. Point it at the
   spec when there is one.
5. **Sequence**: `/plan-execution` turns the plan into stages and one agent prompt per stage.
6. **Build**: run each stage's prompt. Use `/architect` first when the change sets a new module
   shape, and `/frontend-design` for new or reshaped UI. To ship a stage, pick one:
   - `/half-send`: builds, proves, reviews, and opens a PR ready to merge. The default.
   - `/full-send`: the same, and also merges. Only when the user won't be watching.
   - By hand: `/review-loop` for review, then `/pull-requesting` to open the PR.
   - `/council` adds a three-delegate review for risky changes.
7. **Clean up**: `/prune-branches` once the PRs are merged.

### Context

- Keep **Sharpen → Spec → Plan** in one session, so the spec and plan build on the same thinking.
  Mark a human checkpoint at the end of each.
- Start **each Build stage in a fresh session**: it needs only the plan and its stage prompt.
- A `/prototype` lives in its own throwaway code; run it in its own session and bring the answer
  back to the main thread.

Leave out steps the feature doesn't need, and say in one line why for each one you drop. Mark the
steps that need the user (an interview, a prototype review, a plan approval, a merge) as human
checkpoints.

## 3. Report

Keep it short and easy to scan. No preamble, no repeating the request back beyond the one-line
restatement.

1. **Verdict**: one line: `Ready to start`, `Needs N answers`, or `Blocked`, with the reason and the
   route (small / normal / huge).
2. **Workflow** visual (see Output).
3. **Blockers**: two short lists (blocks the start / blocks a step), for example a dirty tree, a
   missing tool or credential, or a recommended skill that isn't installed. Write "None found" if
   empty. Only list what you verified; label guesses as risks.
4. **Human checkpoints**: where the user must decide, approve, or look at something, and when.
5. **Step prompts**: one prompt per step, in order, each in its own fenced `text` block so it can be
   copied in one click. Put a heading above each block with the step number and skill, for example
   `Step 2 · /prototype (new session)`. Each prompt:
   - starts with the skill command (`/grill-with-docs ...`);
   - names the feature and the files or earlier outputs it builds on (spec or plan paths);
   - is at most 4 sentences, because the skill holds the details.

   Example:

   ```text
   /grill-with-docs I want to add CSV export to the reports page (src/reports/*). Focus on which columns to include, how large exports are handled, and who is allowed to export.
   ```

   For the Build steps, give one prompt that tells the user to run the stage prompts from
   `/plan-execution`; don't write those prompts here.
6. **Skipped steps**: one line each, why the step isn't needed.
7. End with one next step (for example: "Start with Step 1 in this session"), following the user's
   global rules for ending a response.

## Output

### In T3 Code (`html_preview` / `html_render` are available)

Render the workflow, blockers, and checkpoints as one HTML visual:

1. Copy [template.html](template.html) to the session scratchpad and replace only the `DATA` object.
   Keep the rest of the template as it is.
2. `html_preview` the file (width 728), fix any console errors or overflow, then call `html_render` with the
   returned `contentHeight` and a title such as "Workflow: <feature>".
3. Below the render, keep the markdown short: the step prompts (as markdown code blocks, not inside
   the HTML), skipped steps, and the next step. Don't repeat what the visual already shows.

`DATA` fields:

- `title`, `verdict` (`ready` | `questions` | `blocked`), `verdictText`
- `tracks`: one per session or branch: `{ name, note, stages: [{ label, mode: "serial" | "parallel", gate?, steps: [{ id, name, detail?, status?, blocked? }] }] }`.
  `name` is the skill command. `detail` is a short note such as its output file. `status` is
  `done` | `todo` | `blocked`. `gate` is a short text for a human checkpoint after that stage.
- `blockers`: `{ start: [{ text, steps }], steps: [{ text, steps }] }`
- `checkpoints`: `[{ when, what }]`

### Anywhere else

Use a fenced ASCII diagram instead of HTML: one line per stage, `→` for serial, and `├─►` branches for
parallel steps, with `[human]` markers on steps that need the user. Put everything else in short
markdown sections in the order above.
