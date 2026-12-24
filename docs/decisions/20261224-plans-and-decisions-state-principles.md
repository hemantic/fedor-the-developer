---
title: Plans and decisions state principles
summary: Plans and decisions describe how the dispatcher is built and how work is done; they do not name the implementation language, runtime, package manager, linter, formatter, or other concrete tools of this repository.
status: accepted
kind: technical
updated: 2026-12-24
---

# Plans and decisions state principles

## Context

On 2026-12-24 the operator removed the previous implementation and then
asked that living documentation stop naming the application stack. The
same day the operator asked that plans and decisions follow the same
rule: keep the principles of construction and development, and drop
concrete technologies.

Several accepted decisions had been written as choices of a language,
runtime, formatter, or linter. Those choices no longer direct later work
once the documents must stay stack-neutral.

## Decision

1. A plan or a decision states the principle: what must be true, why, and
   how later work can tell whether a change follows it.
2. Plans and decisions do not name this repository's implementation
   language, runtime, package manager, test runner, type checker, linter,
   formatter, or deleted source layout.
3. Product surfaces that the dispatcher coordinates may still be named
   when the principle needs them: the repository host, version control,
   the harness, CI, and the released command.
4. A quality rule stays a principle: typed sources, a formatter, a linter,
   tests, coverage that does not fall, a complexity limit, hooks, and CI.
   The tool that enforces the rule is chosen later and is not part of the
   decision.
5. An installed release stays self-contained: it carries the runtime it
   needs. The documents do not name that runtime.

## Alternatives

- Keep the old technology choices in the decision files and only clean
  living documentation. The operator asked to clean plans and decisions
  as well.
- Delete the technology decisions. The principles in them still bind
  later work, so the files stay and the wording changes.

## Consequences

- Later implementation may choose its tools. It still has to meet the
  principles recorded here.
- Quality-gate, typing, format, coverage, and runtime decisions keep
  their filenames. Their titles and bodies now state the principle.
- Current-state notes in plans describe behavior, not deleted source
  paths.
