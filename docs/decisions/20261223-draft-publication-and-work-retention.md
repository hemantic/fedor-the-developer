---
title: Unfinished work is published as a draft pull request
summary: Work may be published before it is ready to ship, but it must be a draft pull request; publishing does not authorize landing or replace saving unmerged work.
status: accepted
kind: product
updated: 2026-12-23
supersedes: 20261223-work-retention-and-new-attempts.md
---

# Unfinished work is published as a draft pull request

## Context

The earlier decision kept unfinished work on a branch and forbade opening a
pull request for it. The operator wants work to be visible on GitHub even
when it is not ready to ship.

## Decision

1. **Publication is not readiness.** Any work may be published as a pull
   request. Work that is not ready to ship is published as a GitHub draft,
   including partial work from a failed run. An existing pull request must
   be in draft before its head is updated with unfinished changes. A missing
   or invalid outcome cannot mark work ready.
2. **Draft is not landable.** A draft cannot enter or advance through either
   dispatcher landing method, including automatic landing. A non-draft is
   not authorization to land either. The existing CI, review, repository
   requirements, and landing mode still apply to the revision being landed.
3. **Keep the work.** On closing an issue, stop its running dispatcher agent,
   save unmerged work to GitHub, and only then remove the worktree. Delete a
   branch only when its work is already in the base branch. If the work
   cannot be pushed, keep the worktree. A failed run can still be retried;
   exhausting retries calls a person.
4. **Reopen means a new attempt.** Start a reopened issue on a new branch
   from the current base and in a new worktree. Link the earlier pull request
   and saved branches for context; they do not complete the new attempt.

## Alternatives

- Keep all unfinished work branch-only, as the earlier decision required.
- Publish partial work as a regular pull request and rely on a comment or
  label to explain that it is not ready.

## Consequences

- Reuse the attempt's pull request; a retry is not a reason to create a
  second one. If GitHub cannot put the existing pull request in draft, do not
  push unfinished changes to its head. Preserve them on a separate saved
  branch or in the worktree, and report that the draft could not be updated.
- There is no pull request to create when there is no publishable diff.
- [Safety and work retention](../plans/20261223-safety-and-work-retention.md)
  owns draft publication and saving work;
  [Review and landing](../plans/20261223-review-and-landing.md) owns promotion
  and landing gates. The rules for CI and releases do not change.
