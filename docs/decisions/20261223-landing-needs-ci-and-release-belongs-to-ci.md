---
title: Landing needs CI, and releases belong to CI
summary: The dispatcher works under the account logged in to gh, lands nothing when CI is off, starts no separate review unless the repository asks for one, and never requests a release.
status: accepted
kind: product
updated: 2026-12-23
---

# Landing needs CI, and releases belong to CI

## Context

[Review and landing](20261223-review-and-landing.md) left four points open: the
GitHub account, landing without CI, a repository that says nothing about review, and
the release after landing. The operator settled them on 2026-12-23.

## Decision

1. **Account.** The dispatcher works under the account that is logged in to `gh`.
   Setup does not ask for a separate one.
2. **No CI, no landing.** With CI off, the dispatcher lands nothing, by any method. A
   person merges every pull request by hand.
3. **Review.** If the repository says nothing about review, no separate review starts.
   The default `SDLC.md` tells the agent to check its own work before the pull request.
4. **Release.** Whether landing leads to a release is up to the repository's CI. The
   dispatcher does not request releases and has no setting for them.

## Alternatives

- Offering a separate GitHub account during setup.
- Merging through GitHub on command when CI is off.
- A repository setting that turns on the release request and names the workflow.

## Consequences

- An agent's comment and the operator's comment have the same author. A check of
  repository access cannot tell them apart, so the dispatcher needs another way.
- GitHub does not let people approve their own pull requests. When `gh` is logged in
  as the operator and the base branch requires an approval, another person must give
  it.
- `/land` with CI off gets an answer that explains why nothing happens. Automatic
  landing with CI off is a settings error.
- `requestRelease` in `packages/dispatch/lib/land.js` does not follow this yet. A
  repository whose release starts only on request must add a trigger to its workflow
  before the request is removed.
