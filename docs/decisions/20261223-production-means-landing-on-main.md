---
title: Production means landing on the base branch
summary: In user documentation, bringing work to production means landing it on the repository base branch, usually main; a later deploy by CI is a separate step of the repository.
status: accepted
kind: product
updated: 2026-12-23
---

# Production means landing on the base branch

## Context

User documentation said Fedor can take a signal through to production and
then left release and deploy to CI. The operator clarified on 2026-12-23
that, in this product, bringing work to production means merging it into
`main`, even when CI performs the actual rollout afterwards.

## Decision

1. In user documentation, довести до прода means land the change on the
   repository base branch. For the usual repository that branch is `main`.
2. Fedor can take a signal, a ready issue, or a Dependabot pull request
   through to that landing: collect or take the work, prepare the fix,
   resolve conflicts, and merge.
3. Deploy, release, and rollout after the merge belong to the repository CI.
   They are not part of the promise "довести до прода".
4. The repository may use another base branch name. Documentation then still
   means landing on that configured base branch.

## Alternatives

- Treat production as the live deployment. The operator declined this: the
  dispatcher does not deploy, and the delivery the team waits for is the
  merge into `main`.

## Consequences

- [Capability and default behavior](20261223-capability-and-default-behavior.md)
  stays in force for the split between capability and defaults. Its wording
  about production is read through this decision.
- [Tools and deployment belong to the repository](20261223-tools-and-deployment-belong-to-the-repository.md)
  stays in force: the dispatcher still does not deploy, roll back, or
  request a release.
- Pages in `docs/user/` use this meaning of production.
