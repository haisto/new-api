---
name: upstream-merge-friendly
description: >-
  Keep fork changes small and upstream-merge friendly for new-api. Use before
  writing, fixing, or refactoring any code in this repository, especially when
  editing files that also receive updates from upstream/main. Prefer new
  fork-owned files and extension points over large edits to upstream files so
  future rebases and merges stay low-conflict.
---

# Upstream Merge Friendly Changes

This repository tracks upstream and regularly merges it. Large changes inside
upstream-owned files are expensive to rebase and resolve later. Optimize for a
small, local diff against upstream, not just for a clean local implementation.

## Rules

- Prefer additive, fork-owned files over modifying shared upstream files.
  Examples: new service/helper/component files, new settings files, or a new
  module wired in through a narrow entry point.
- When an upstream file must change, keep the edit as small and localized as
  possible. Touch only the lines required for the behavior; avoid nearby
  cleanup, reordering, reformatting, comment rewrites, or renaming.
- Use extension points instead of changing core logic broadly: option fields,
  interfaces, callbacks, registries, middleware hooks, feature gates, plugin
  APIs, or adapters. Add one explicit call-site hook rather than duplicating or
  rewriting upstream logic.
- Do not refactor upstream code as a side effect of a feature or fix. Separate
  unrelated refactors into clearly scoped, optional changes.
- Keep upstream signatures, public APIs, existing defaults, error messages, and
  behavior intact unless the task requires changing them. Preserve nil/empty
  and zero-value semantics.
- Frontend: prefer feature-local components/hooks/lib files under the feature
  directory; avoid large edits to shared UI primitives, shared layout, global
  CSS, locale files beyond needed keys, and root config unless necessary.
- Backend: prefer new files or new helpers under the relevant domain package;
  avoid broad edits to shared models, core routers, relay entry points, and
  billing/usage paths unless unavoidable. Wire through one narrow call site.
- Do not edit generated files, dependency lockfiles, vendored code, or broad
  shared config merely for style or convenience.
- New regression tests belong in fork-owned or dedicated test files where
  possible. Add the minimal case needed; avoid rewriting upstream test suites.
- Before finishing, inspect the diff as a merge maintainer would:
  - Is every changed upstream file strictly required?
  - Can the edit be moved into a new file or behind one hook?
  - Are hunks inside upstream files small, contiguous, and free of unrelated
    formatting or reordering?
  - Would this conflict easily with an upstream update to the same file?

## Quick Decision Order

1. Can the behavior live in a new fork-owned file/module/component?
2. Can it be enabled through an existing extension point or one new hook?
3. If an upstream file must change, can the edit be reduced to a few
   contiguous lines with no unrelated refactor?
4. Only then consider a broader change to upstream code, and clearly explain
   why the smaller options were insufficient.
