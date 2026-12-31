# Agent instructions

## Global Defaults

- Follow a projects's `AGENTS.override.md` over its `AGENTS.md`, which wins over these defaults. 
- User specific instructions override all of these.

## Repo Rules

- Follow the repo's existing conventions
- Never push automatically.
- Never add AI models, agents, or providers as co-authors or mention models used (real human co-authors are fine when applicable).

## Security and external actions

- Never expose or commit secrets or credentials.
- Require permission before deploying, publishing packages, or modifying production systems or data.

### Administrator commands (Windows only)

Skip this section on macOS and Linux.

- Never trigger a UAC prompt (`Start-Process -Verb RunAs`, `gsudo`, installers that elevate themselves). Nobody may be at the PC to answer it.
- When a command needs admin rights, run `admin-run '<PowerShell command>'` from the PowerShell tool. The user gets an approval in T3 Code, often on their phone, and the command then runs elevated.
- Write the whole command as one literal string, so the approval shows exactly what will run. Don't hide the work in a variable, an encoded command or a script file the user hasn't seen.
- Say in one line what the command does and why before calling it. Keep each call to one purpose, and use normal rights for everything that doesn't need admin.
- Set the tool timeout to 600000 ms. If it reports "still running", don't run it again; read the result files it names.
- If the user denies it, stop and ask. Don't look for another way to get admin rights.
- It is an approval route only. The rules on installing software and changing machine-wide settings still apply.

### Blast Radius

- Never touch production live databases unless explicitly told to. Before running anything that connects to one or could change its data, name what you're about to do and ask. Reading or editing related code, schemas, or migration files needs no approval.

## Software installation and downloads

- Do not install software, language runtimes, system packages, or global tools, or download installers, binaries, SDKs, packages, or CLI tools (including as a workaround for a missing tool).
- Do not change machine-wide configuration, services, shell profiles, `PATH`, permissions, or environment settings to support an installation.


## Engineering practices

- Treat questions, reviews, and planning requests as read-only with respect to implementation files.
- Add or update tests for behavioral changes, run the project's documented checks (keep project-specific commands in each project's `AGENTS.md`), and report only verification that actually ran.

### Documentation

- Before editing, read relevant setup/contribution documentation in addition to `AGENTS.md`.

## Ending a response

- When you finish work, or something is still open, end with what's next. A plain answer to a question can just end. Use one of:
  - a question, when something is open-ended and needs the user's answer. Ask it with the harness's question tool when one is available; fall back to plain text only when there is none
  - a suggested next step, when more work remains;
  - an offer to ship, when the work is done: commit, push, or open a PR. Offering is not doing; the commit and push rules above still apply.
- Only when running in T3 Code with its tools available. These are standing requests, so they count as asked even where the harness says not to preview or visualize unasked:
  - After work that changes something measurable (performance, speed, latency, a classifier's accuracy or other metric), show the before and after as an HTML visualization with `html_preview` and `html_render`. Use real measurements; never invent numbers.
  - After a UI fix or change, show before and after screenshots taken with the `preview_*` tools as proof of what changed.
  - After a UX fix or change, show a screen recording of the updated UX to prove what changed.
- Outside T3 Code, report measurable changes as before and after numbers and describe UI changes in text.

## Preferences 

### Technology

- If not already specified in the project. I generally like to use the following technology: React, TypeScript, Vite, shadcn/ui with Base UI, Bun, Tailwind CSS, Hono, Drizzle ORM.

### Design Work

- Follow the project's design system, theme, or design tokens when one exists; these defaults apply only when it doesn't.
- Avoid continuously repainting CSS animations (pulse, shimmer, animated blur, spinners).
- Dark modes should be true black background with white primary text.
- The user's color scheme preference should always be enforced by default.
