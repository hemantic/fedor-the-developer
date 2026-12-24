---
title: Every install requires gh
summary: The install command needs gh, present and logged in, also when it only installs Fedor on the machine; without it, nothing is installed.
status: accepted
kind: product
updated: 2026-12-25
---

# Every install requires gh

## Context

[One-command install](20261224-one-command-install.md) checks `gh` only
before repository setup, so a global install could finish without it. The
approved plan also requires the installer to verify the release attestation
before it activates a version. The programs an operating system already has
for download and unpacking cannot verify an attestation. `gh` can.

On 2026-12-25 the operator was asked how to verify a first install on a
machine without `gh`, and chose to require `gh` for every install.

## Decision

1. The install command checks that `gh` is present and logged in before it
   installs anything, whichever directory it runs from.
2. If the check fails, it installs nothing and says how to install `gh` and
   log in.
3. The installer verifies the release attestation through `gh`.

This replaces the part of point 3 of
[One-command install](20261224-one-command-install.md) that applies the
check only before repository setup, and its statement that a global install
needs only `git` and a writable `~/.fedor`. It adds `gh` to the needs of the
dispatcher itself in point 2 of
[Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md).
The rest of both decisions stays. `gh` is still not bundled.

## Alternatives

- Download a separate verifier of a fixed version. The installer would
  then carry and update one more program.
- Trust HTTPS and a checksum for the first install, and verify the
  attestation only on updates. The first install would be the weakest one.

## Consequences

- A missing harness still does not stop a global install.
- Write access to a repository is still checked only when an application is
  connected.
