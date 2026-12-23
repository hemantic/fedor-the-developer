---
title: Capability and default behavior
summary: User documentation states what Fedor can do when the repository enables it; cautious defaults do not hide that capability. Production means landing on the base branch.
status: accepted
kind: product
updated: 2026-12-23
---

# Capability and default behavior

## Context

The operator asked for user documentation that sells the product to founders
and small-team leads. A first draft described the conservative defaults as if
they were the product's limit: collected issues wait for a person, landing
waits for a command, and Dependabot is only queued. The operator settled on
2026-12-23 that documentation must say what Fedor can do. Default behavior
does not have to be the autonomous path.

## Decision

1. User documentation states capabilities separately from defaults. If the
   repository can enable a path, the product can do that work.
2. Fedor can take a signal from Sentry, Grafana, or Aikido through to
   production: collect the problem, start the work, prepare the fix, resolve
   conflicts with the rest of the system, and land the change on the base
   branch. Production here means that landing, usually into `main`, as
   [Production means landing on the base branch](20261223-production-means-landing-on-main.md)
   records.
3. Fedor can take Dependabot pull requests through the same path: queue them,
   repair CI and conflicts, and land them.
4. Defaults stay cautious unless the repository says otherwise. A collected
   issue waits for a person to start it. Landing waits for a person's command.
   A Dependabot pull request is not rewritten until it is handed over. CI stays
   off until the repository turns it on.
5. Enabling the autonomous path is repository configuration: automatic start
   for a source, CI on, automatic landing, and handover of a Dependabot pull
   request when it needs repair. The dispatcher still does not deploy, roll
   back, or request a release.

## Alternatives

- Describe only the defaults on the main page. The operator declined this:
  a reader would conclude that Fedor cannot close the loop.
- Make the autonomous path the default. The operator did not ask for that.

## Consequences

- [Collecting work through the harness](20261223-collecting-work-through-the-harness.md),
  [Review and landing](20261223-review-and-landing.md),
  [Which work the dispatcher takes](20261223-which-work-is-taken.md), and
  [Tools and deployment belong to the repository](20261223-tools-and-deployment-belong-to-the-repository.md)
  stay in force. This decision changes how those rules are presented, and
  confirms that the enabled path is part of the product.
- User pages in `docs/user/` follow this split.
- If Dependabot repair should start without `/take`, that needs a later
  decision. Until then the capability includes repair after handover.
