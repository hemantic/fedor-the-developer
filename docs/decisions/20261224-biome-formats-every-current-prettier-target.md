---
title: Formatter covers every current format target
summary: The formatter covers every file the current format scripts cover: sources, JSON, Markdown, YAML, defaults, skills, and the root Markdown, JSON, and YAML files.
status: accepted
kind: technical
updated: 2026-12-24
---

# Formatter covers every current format target

## Context

[Formatter and linter stay separate](20261224-biome-formats-eslint-lints.md)
left open which of the current format targets the formatter would take.

On 2026-12-24 format and format check covered:

- package sources, JSON, and Markdown
- `defaults/`
- `skills/`
- root Markdown, JSON, and YAML

The same day the operator said the formatter covers all of those.

## Decision

1. The formatter covers every target the current format scripts cover,
   including Markdown, YAML, `defaults/`, and `skills/`.
2. After the sources become typed, the same rule applies to the typed
   sources that replace the previous files.
3. The previous formatter is removed only after the new format check
   covers that whole set.
4. A file type in that set that the formatter cannot format is a defect
   in the switch, not a reason to keep the previous formatter for a
   leftover glob.

## Alternatives

- Format only package sources and JSON, and keep the previous formatter
  for Markdown and YAML. The operator asked the formatter to cover
  everything.
- Drop Markdown and YAML from the format gate. That would shrink the
  current check.

## Consequences

- The formatter config includes the current format globs, with typed
  sources after the rewrite.
- Markdown files with YAML front matter, such as plans and decisions,
  need front-matter parsing enabled.
- The first format of the tree will rewrite files that the previous
  formatter and the new formatter lay out differently. That rewrite
  lands with the formatter switch.
