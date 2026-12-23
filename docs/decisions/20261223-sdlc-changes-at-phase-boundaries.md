---
title: Adopt SDLC changes at phase boundaries
summary: New work takes the active SDLC version; existing work finishes its current phase under the version it started with and takes the active version at the next phase.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Adopt SDLC changes at phase boundaries

## Context

Repository settings can change without restarting the service. An agent,
CI run, or landing operation may already be working under an earlier
version of the process. The operator chose phase boundaries as the point
where existing work changes policy.

## Decision

1. Activate a repository policy as a matched, validated version of
   `SDLC.md` and the relevant `.fedor/` settings. Keep the last active
   version while a new version is invalid or its match is unconfirmed.
   The existing [settings-layer](20261222-settings-layers.md) mismatch
   behavior still applies.
2. Select the active version at the start of a new work unit or attempt.
   Store the policy version for the executing phase. Waiting, retrying or
   resuming that same phase after restart or transfer keeps its version;
   they are not new phases.
3. Before entering the next phase, select the then-active version and
   revalidate the work against that phase's inputs and gates. A check or
   review performed under the prior version is usable only if it still
   satisfies the new requirements for the same revision. Do not silently
   change the base of an existing PR or discard work when a new rule is
   incompatible; preserve it and expose the reason the next phase cannot start.
4. Versioning the SDLC does not freeze GitHub's live repository rules or
   the dispatcher's permission checks. They still apply to mutations.

## Alternatives

- Switch every running phase as soon as the settings change.
- Freeze the entire attempt under its initial SDLC until completion.

## Consequences

Keep the process snapshots and their identities for as long as a phase
uses them, including across restart or transfer. The
[setup plan](../plans/20261222-settings-layers-and-setup.md) owns activation
and selection; the [landing plan](../plans/20261223-review-and-landing.md)
applies the policy at the review and landing boundaries.
