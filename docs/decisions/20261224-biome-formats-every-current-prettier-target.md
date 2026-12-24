---
title: Biome formats every current Prettier target
summary: Biome formats every file the current Prettier scripts format: package sources, JSON, Markdown, YAML, defaults, skills, and the root Markdown, JSON, and YAML files.
status: accepted
kind: technical
updated: 2026-12-24
---

# Biome formats every current Prettier target

## Context

[Biome formats and ESLint lints](20261224-biome-formats-eslint-lints.md)
left open which of the current Prettier targets Biome would take.

On 2026-12-24 `npm run format` and `npm run format:check` covered:

- `packages/**/*.{js,ts,json,md}`
- `defaults/**/*`
- `skills/**/*.md`
- root `*.md`, `*.json`, `*.yml`

The same day the operator said Biome formats all of those.

Biome 2.6 formats JavaScript, TypeScript, JSON, YAML, and Markdown.

## Decision

1. Biome is the formatter for every target the current Prettier scripts
   cover, including Markdown, YAML, `defaults/`, and `skills/`.
2. After the TypeScript rewrite, the same rule applies to the `.ts`
   sources that replace the `.js` files.
3. Prettier is removed only after Biome's format check covers that whole
   set.
4. A file type in that set that Biome cannot format is a defect in the
   switch, not a reason to keep Prettier for a leftover glob.

## Alternatives

- Format only package sources and JSON with Biome, and keep Prettier for
  Markdown and YAML. The operator asked Biome to format everything.
- Drop Markdown and YAML from the format gate. That would shrink the
  current check.

## Consequences

- `biome.json` includes the current Prettier globs, with `.ts` after the
  rewrite.
- Markdown files with YAML front matter, such as plans and decisions,
  need Biome front-matter parsing enabled.
- The first Biome format of the tree will rewrite files that Prettier
  and Biome lay out differently. That rewrite lands with the formatter
  switch.
