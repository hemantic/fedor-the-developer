---
title: Review and landing
summary: Work lands on a person's command through the dispatcher's own merge queue by default, automatic landing and separate review are switched on by the repository, a reviewer never edits code, and a merge made by a person is normal.
status: accepted
kind: product
updated: 2026-12-23
---

# Review and landing

## Context

The path from a finished pull request to the base branch was fixed in code. The
operator settled how it should work on 2026-12-23.

## Decision

1. **When.** A finished task lands on a person's command. A repository can switch on
   automatic landing explicitly.
2. **How.** The dispatcher's own merge queue is the default. It is one of the main
   features of the project. Merging the pull request through GitHub is the
   alternative.
3. **Reviewer.** A reviewer only reports findings and never edits code. The agent
   that did the task fixes them, and the result goes through CI again. The number of
   rounds is limited, and then a person decides.
4. **Whether there is a review.** The repository decides. A repository may also put
   the review into its instructions for preparing a pull request. The dispatcher then
   starts no separate review, and that is a normal setup.
5. **Merges by people.** A person merging a pull request or changing the base branch
   is normal. It does not stop the dispatcher, which updates the remaining work when
   needed.

## Alternatives

- Merging through GitHub as the default, with the queue as an option. The operator
  declined this.
- A reviewer that commits its own fixes, as the code does today. Those commits are
  not published, and nobody else checks them.

## Consequences

- The queue must be reliable enough to be the default, so its dead ends are to be
  fixed and not worked around.
- Existing code does not follow this yet: the reviewer's prompt asks for commits,
  any outside change to `main` pauses claiming, and the `ship:auto` label lands work
  without a repository setting.
- The queue verifies work with CI, and
  [CI is off by default](20261223-minimal-first-start-without-labels-or-ci.md). Without CI
  the dispatcher lands nothing, see [landing needs CI](20261223-landing-needs-ci-and-release-belongs-to-ci.md).
- The work is planned in
  [20261223-review-and-landing.md](../plans/20261223-review-and-landing.md).
