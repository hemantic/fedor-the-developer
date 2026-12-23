---
title: Which work the dispatcher takes
summary: Take the oldest ready ticket that is unassigned or assigned to the dispatcher's account and not blocked by an open issue; use one base branch and no stacked pull requests; take a pull request without an issue only on /take, never from a fork; land Dependabot through the queue.
status: accepted
kind: product
updated: 2026-12-23
---

# Which work the dispatcher takes

## Context

The dispatcher takes the oldest ticket with `go` and looks at nothing else. GitHub Flow
has many variants, and some of them were not covered at all. The operator chose what to
support for now on 2026-12-23.

## Decision

1. **Order.** The oldest ready ticket first. There are no priorities for now.
2. **Assignee.** A ticket is taken when it is unassigned, or assigned explicitly to the
   account that the dispatcher works under.
3. **Dependencies.** A ticket that GitHub shows as blocked by an open issue is not taken
   until that issue is closed.
4. **Control.** No commands to pause, resume, or cancel are added for now.
5. **Stacked pull requests.** Not supported for now. A dependent task waits until the
   first one is in the base branch.
6. **Other base branches.** One base branch per repository for now. Moving changes to
   release branches is left to people or CI.
7. **Pull requests without an issue.** The dispatcher leaves them alone. A person with
   write access can hand one over with `/take`, and the dispatcher then fixes its CI,
   conflicts, and review comments.
8. **Forks.** Pull requests from forks are not taken, even on command, because their
   code would run on the operator's machine.
9. **Dependabot.** Its pull requests go through the merge queue by the same rules as all
   others.

## Alternatives

- Priority labels, and milestones.
- `/pause`, `/resume`, and `/cancel`, and treating a removed label as a pause.

## Consequences

- When the dispatcher works under the operator's own account, a ticket that the operator
  assigned to themselves is taken once it is marked ready.
- To stop a task, a person closes the issue, which saves the work, or takes the task over
  in a chat.
- `claimGoIssues` in `packages/dispatch/lib/tick.js` and `shipDependabot` in
  `packages/intake/lib/dependabot.js` do not follow this yet.
