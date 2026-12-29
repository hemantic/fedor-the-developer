---
title: The dashboard page is typed and built into the program
summary: The page is typed sources without a runtime dependency, compiled by the build and embedded in the program; the browser toolchain is needed only for the gates of the page.
status: accepted
kind: technical
updated: 2026-12-29
---

# The dashboard page is typed and built into the program

## Context

The earlier page was one file with untyped scripts. Here
[sources are typed](20261224-sources-move-to-typescript.md) and
[the build is what runs](20261225-build-is-what-runs.md). An installed version
[needs no separate runtime](20261223-minimal-self-contained-runtime.md).

## Decision

1. The page is written in a typed language and uses no framework.
2. The build compiles it and embeds it in the program. The compiled page is not
   committed.
3. The compiler of the page is a tool of the main toolchain. Building and
   releasing need no second runtime.
4. The gates of the page may use a second runtime. They run in a CI job of
   their own, apart from the gates of the program.

## Alternatives

- One file with plain scripts, as before. No types and no tests of its parts.
- A framework. The page is one screen, and each dependency needs updates.
- Committing the compiled page. It could differ from its sources.

## Consequences

- A build without the page step gives a program that says so and does not
  serve the page.
- Work on the page needs the second runtime. Work on the program does not.
