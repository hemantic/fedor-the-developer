---
title: The installer provides the command
summary: After the one-command install, fedor is found by its name on every supported system without a manual step, so the installer may add a line to the shell profile of the person.
status: accepted
kind: product
updated: 2026-12-28
---

# The installer provides the command

## Context

Every document calls the program `fedor`. The installer put it in
`~/.fedor/bin`, changed no profile, and printed a line for the person to add.
On 2026-12-28 the operator missed that line in the output, and the documented
`fedor init` ended with "command not found". The operator asked that the
installer itself makes the commands of the documents work on all target
systems.

## Decision

1. After the one-command install, a new terminal finds `fedor` by its name on
   macOS and Linux. No step is left to the person.
2. The installer may write to the shell profile of the person for this. It
   adds only its own marked line, adds it once, and changes no other text.
3. It writes only inside the home directory, needs no administrator rights,
   and never replaces another program called `fedor`.
4. When it cannot do this, the installation still finishes, and the installer
   says what to add by hand.

## Alternatives

- Print the line and leave the profile to the person. This was the behavior
  that failed.
- Write the full path `~/.fedor/bin/fedor` in every document. The operator
  asked that the documented commands work as they are.
- Put a link in a system directory such as `/usr/local/bin`. It often needs
  administrator rights, and on a new Mac the directory does not exist.

## Consequences

- An installer cannot change the `PATH` of the terminal that started it. That
  terminal finds the command only when a directory of the person was on its
  `PATH` already. Otherwise the installer prints the line for it.
- A new supported shell or system needs its profile in the installer and in the
  end-to-end test.
- A machine with an earlier version gets this by running the install command
  again. An update changes no profile.
