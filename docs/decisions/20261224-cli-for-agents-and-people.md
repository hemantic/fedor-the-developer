---
title: CLI for agents and people
summary: Every fedor command is convenient for an agent that sets parameters and reads results, and the same command stays convenient for a person in interactive mode.
status: accepted
kind: product
updated: 2026-12-24
---

# CLI for agents and people

## Context

Install, `fedor init`, and the other commands are used both by a person at
a terminal and by an agent the person asked to do the work. Flags and help
already let a command run without a prompt. An agent still needs a stable
way to set parameters and to read what happened. A person still needs a
clear dialogue.

The operator asked on 2026-12-24 that an agent find it easy to set
parameters and get results, that this be documented and implemented, that
interactive mode remain for the person, and that the requirements apply
to every command.

## Decision

1. **One contract for every command.** The rules in this decision apply
   to every released `fedor` command, including help, install's call into
   `fedor init`, and later commands. A command is incomplete until it
   follows them.
2. **The agent sets parameters with flags.** Every choice is a flag, as
   [CLI flags and help](20261224-cli-flags-and-help.md) already requires.
   The same flag names work on every command that has that choice.
3. **The agent reads a structured result.** Every command can print one
   JSON result that names success or failure, what changed, and the next
   action. The agent does not have to scrape a paragraph to learn the
   outcome.
4. **Interactive mode stays for the person.** At a terminal, a command
   may ask the missing questions. The prompts show the allowed answers
   and the default, and they stay short. A person can finish the same
   work without memorizing flags.
5. **Documented and implemented together.** `docs/user/commands.md`
   describes the flags, the JSON result, and the interactive prompts.
   Tests fail when a command's behavior, its help, or that page disagree.

GitHub comments such as `/go` stay comments. Login to `gh` or a harness
still needs the person when a browser or a device code is required.

## Alternatives

- Leave agents to read the human prose. The outcome then depends on
  wording, and a small text change breaks the agent.
- Make JSON the only output. A person at a terminal then loses a readable
  dialogue.
- Give each command its own result shape and its own flag names. An agent
  has to learn every command separately.

## Consequences

- The CLI plan lists the shared flags, the JSON fields, the exit codes,
  and the prompt rules.
- User pages for install and setup tell an agent to pass flags and to
  read the JSON result.
- The previous command-line entries, which mix JSON and text without this
  contract, do not follow it yet.
