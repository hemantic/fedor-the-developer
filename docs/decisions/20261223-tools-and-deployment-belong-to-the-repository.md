---
title: Tools and deployment belong to the repository
summary: The dispatcher knows no language, linter, or framework, only the commands a repository names and the results of its CI, and it never deploys, rolls back, or releases.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Tools and deployment belong to the repository

## Context

The dispatcher grew around one PHP application. It checks for Composer, Pint, and Rector,
counts PHPStan exceptions, and can deploy to production and roll back. The operator
settled these points on 2026-12-23.

The operator agreed to leave releases and deployment to CI on one condition: CI must
handle fast development. Before, a release started after every landing. Releases were too
frequent and overlapped.

## Decision

1. **No knowledge of tools.** The dispatcher's code, prompts, and defaults name no
   language, framework, linter, package manager, or build tool. A repository names its
   commands in `.fedor/project.json`. The dispatcher runs them and looks only at whether
   they succeeded and what they printed. Without a command, the step does not exist.
2. **Checks and linters belong to CI.** The dispatcher reads the results of the checks.
   It does not measure code quality itself.
3. **No deployment.** The dispatcher does not deploy, roll back, or watch a rollout.
4. **Releases without overlap are solved in CI**, in this way:
   - A release starts on a schedule or by hand, not after every landing.
   - The whole release, from the tag to the end of the deployment, is in one
     `concurrency` group without cancelling the running one. GitHub then keeps one
     release running and at most one waiting.
   - A run chooses its commit after it starts: the newest one on the base branch with
     green checks. The commit that triggered the run may be old by then.
   - A run ends without a release when nothing has changed since the last one.

## Alternatives

- Keeping the deploy train and repairing it. It is a second release system next to CI, and
  needs access to production on the operator's machine.
- Keeping the release request in the dispatcher, which collects several landings into one
  release. It covers only landings through the queue, and ties releases to a running
  dispatcher.
- Release after every landing with `concurrency` alone. It prevents overlap, but releases
  still follow each other without a pause.

## Consequences

- A repository that relies on the release request needs its workflow changed first.
  [Landing needs CI](20261223-landing-needs-ci-and-release-belongs-to-ci.md) already
  requires this before the request is removed.
- Between scheduled releases, landed work waits. An urgent fix is released by hand.
- A failure caused by something outside the code, such as a new security advisory, has to
  be recognized by which checks fail, not by words in the log.
- Code that does not follow this yet: `packages/intake/lib/deploy.js`, `quality.js`, and
  `ship-gate.js`; `composer-vendor.js`, `mq-failure.js`, and parts of `land.js`,
  `agent.js`, `tick.js`, `publish.js`, `dev.js`, and `cleanup-orphans.js` in
  `packages/dispatch/lib/`.
