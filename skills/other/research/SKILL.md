---
name: research
description: Investigate a question against high-trust primary sources and capture the findings as a Markdown file in the repo. Use when the user wants a topic researched, docs or API facts gathered, or reading legwork delegated to a background agent.
metadata:
  usage: "Ask to research a question. It reads primary sources, can run as a background agent, and saves cited findings as a Markdown file in the repo."
---

When the research will take more than a few reads, spin up a **background agent** with a fresh context window so you can keep working while it reads. For a quick lookup, or if you are already running as a subagent, do the research yourself.

Its job:

1. Investigate the question against **primary sources** (official docs, source code, specs, first-party APIs), not a secondary write-up of them. Follow every claim back to the source that owns it.
2. Write the findings to a single Markdown file, citing each claim's source.
3. Save it where the repo already keeps such notes; match the existing convention, and if there is none, put it somewhere sensible and say where.
