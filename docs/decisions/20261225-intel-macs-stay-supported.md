---
title: Intel Macs stay supported
summary: Releases keep an archive for Intel Macs after 2028 as well; what the dispatcher is built with must be able to target them.
status: accepted
kind: product
updated: 2026-12-25
---

# Intel Macs stay supported

## Context

The plans promise archives for macOS and Linux on both processors. macOS 26
is the last version for Intel Macs, and tools are starting to reduce their
support for that platform, some of them in 2028.

On 2026-12-25 the operator was asked whether Intel Macs are needed, and
answered that they are, also after 2028.

## Decision

1. Each release has an archive for Intel Macs, also after 2028.
2. A language, runtime, or dependency is chosen with this in mind. One that
   is known to drop Intel Macs in 2028 is not chosen for the released
   dispatcher.

## Alternatives

- Support Intel Macs only as long as the chosen runtime does.
- Support only Apple silicon and Linux.

## Consequences

- Hosted CI machines with an Intel processor may end before this support
  does. Testing on that platform then needs another machine.
- No end date is set. Ending the support takes a new decision.
