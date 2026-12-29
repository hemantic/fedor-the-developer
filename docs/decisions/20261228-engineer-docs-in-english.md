---
title: Documentation is in English
summary: English is the primary language of all documentation; the README and engineer pages address engineers who run coding agents, docs/user/ addresses founders and team leads; say that outside contributions are not accepted for now.
status: accepted
kind: product
updated: 2026-12-28
---

# Documentation is in English

## Context

The README is in English and sends its reader to install pages in Russian. It
serves neither engineers nor founders well. The operator settled the language
and three related questions on 2026-12-28, while the plan
[Engineer-facing description of Fedor](../plans/20261228-engineer-facing-docs.md)
was prepared.

## Decision

1. The README and the pages for engineers (how it works, security,
   contributing, and the index of `docs/`) are in English. Their reader is an
   engineer or hobbyist who already runs coding agents.
2. `docs/user/` is in English too. Its reader is a founder or a team lead. The
   translation is the work of [issue 10](https://github.com/hemantic/fedor-the-developer/issues/10).
3. An English reader can install Fedor and land a first ticket without a page
   in another language.
4. The project does not accept issues or pull requests from outside for now.
   The documents say so.
5. Vulnerabilities are reported through GitHub's private vulnerability
   reporting.
6. Published examples do not link to a test repository for now. They stay as
   text and recordings of a real run.

## Alternatives

- Keep `docs/user/` in Russian for its first readers. The operator asked for
  English everywhere.

## Consequences

- Until the translation is done, the README has to carry enough of install and
  the first ticket itself. The pages in `docs/user/` do not follow point 2 yet,
  and tests match some of their Russian phrases.
- The operator turns on private vulnerability reporting in the settings of the
  repository before the security page is published.
- The README does not follow points 3 and 4 yet.
