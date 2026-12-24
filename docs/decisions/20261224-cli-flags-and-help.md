---
title: CLI flags and help
summary: Every choice a fedor command can ask for also has a flag, a fully specified command does not prompt, and help lists the commands and their parameters.
status: accepted
kind: product
updated: 2026-12-24
---

# CLI flags and help

## Context

`fedor init`, install, and `fedor tune` ask the person questions: which
harness to use, whether to create a configuration, whether to take CI.
An agent, and a person who already knows the answers, needs to give those
answers on the command line. The previous CLI help belongs to the old
command-line entries and does not describe the released commands.

The operator asked on 2026-12-24 that every action available through a
command can be given with a flag, and that help prints the commands and
their parameters.

## Decision

1. **A flag for every choice.** Every choice a `fedor` command would
   otherwise ask in a prompt has a flag. The command accepts that flag
   in place of the prompt.
2. **No prompt when the answers are present.** If every choice the
   command needs is given by a flag, it does not prompt and does not
   read the person's answers from the terminal.
3. **A missing choice.** If a needed choice is missing and the terminal
   can ask, the command asks. If the terminal cannot ask, the command
   changes nothing, exits with an error, and names the missing flag.
4. **Help.** `fedor help` and `fedor --help` list the released commands.
   `fedor <command> --help` lists that command's parameters, what each
   one does, and its allowed values. `-h` is the short form of `--help`.
5. **Unknown flags.** An unknown flag is an error. The message names the
   command and the closest known flag.

GitHub comments such as `/go` stay comments. They are not CLI flags.
Settings and keys still live in files. A flag chooses a value for one
run; it does not replace the settings files.

## Alternatives

- Keep harness, configuration, and CI as prompts only. An agent then
  cannot finish `fedor init` without a person at the terminal.
- Put the answers in environment variables. That conflicts with
  [One command and strict settings](20261223-one-command-and-strict-settings.md).
- Print help only in the repository README. The command the person runs
  would not show its own parameters.

## Consequences

- The command inventory in the plans and in `docs/user/commands.md` lists
  the flags next to the commands.
- A test fails when a command can prompt for a choice that has no flag,
  and when help omits a released command or flag.
- The old command-line usage text is replaced by this help when the released
  CLI lands.
