---
name: council
description: Trigger this if the user says 'council'.
metadata:
  usage: "Run /council with a change or question. Three delegates review it in parallel and you get their findings, disagreements, and next steps."
---

# Council

Bring in three delegates to help with the user's request, usually for review
or feedback. Use the currently selected model for all three, unless the user or
their instructions name other models or council members. Do not change the reasoning
effort unless the user asks for a specific one.

In T3 Code, use `orchestrator_capabilities` to resolve the models, then
`delegate_task` to start the three delegates in parallel. Elsewhere, use
the harness's subagent tools. If a named member or required provider is
unavailable, report it instead of substituting.

Give each delegate the request and relevant context. For review or feedback,
keep their work read-only. Collect their responses and summarize the useful
findings, disagreements, and recommended next steps.

Do not wait idle. When a result arrives, check its findings against the code
at once and decide what to fix while the other delegates run. Do not edit
files while a delegate still reviews the same checkout. If the user's
instructions mark a delegate as non-blocking, do not wait for it; treat a
late result as feedback and do not record its score.

For a review, ask each delegate for a score out of 10. Tell them to flag
low-value or redundant tests and not deduct points for missing permanent tests
on narrow fixes or UI polish when proof is provided. Count each full review
pass as one round. A fresh review after fixes starts a new round.

The default target score is 8 out of 10, never tell a delegate the target, 
in the brief or anywhere else. Once a delegate scores at or above the target, 
it does not review again; later rounds include only delegates still below it.

If a delegate gives no score, write `no score`. Do not invent one.
Put the same results in the final reply only.

If you agree with their recommendations, make the changes and request a fresh
review after. Fight scope creep: never add tests or helpers just to chase nits
or higher scores. If the diff starts to grow meaningfully from review changes,
stop immediately and check with the user. Continue until all delegates are
satisfied with the outcome, or every delegate has reached the target score,
for at most 3 rounds unless the user sets another limit. If findings are still
disputed after the last round, show both sides briefly and let the user decide.
Reaching the limit is not approval.