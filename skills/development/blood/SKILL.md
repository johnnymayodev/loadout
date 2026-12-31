---
name: blood
description: Write, test and ship Blood code, or work on the Blood compiler. Use when a task touches `.blood` files, a `package.blood` or `workspace.blood`, a Blood store directory, `@derive`, the compiler under `compiler/`, or a Blood diagnostic that needs decoding.
metadata:
  usage: "Loads on its own when you work on Blood code. It points to the skill that ships with your installed Blood version, so Blood must be installed."
---

# Blood

Blood ships its own skill with each compiler version. Read that one and follow
it, because the syntax changes between releases:

1. If the project's `package.blood` or `workspace.blood` pins
   `toolchain: "X.Y.Z"`, read `~/.blood/toolchains/vX.Y.Z/share/skill/SKILL.md`.
2. Otherwise, read `~/.blood/default/share/skill/SKILL.md`.

Its links to `references/` and `examples/` are relative to the directory it is
in, not to this one.

If the file is missing, run `blood --version`:

- If it works, use `blood guide list` and `blood guide <topic>` instead.
- If it fails, Blood isn't installed or isn't on `PATH` (check
  `~/.blood/bin/blood`). Ask the user before installing it from
  https://github.com/anomalyco/blood.
