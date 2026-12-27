---
title: CLI flags and help
summary: Every fedor command takes flags, prints a JSON result for an agent, keeps a convenient interactive mode for a person, and documents both.
status: done
updated: 2026-12-27
part_of: 20261222-dispatcher-target-architecture.md
requires:
  - 20261222-settings-layers-and-setup.md
decisions:
  - 20261223-one-command-and-strict-settings.md
  - 20261223-released-command-names.md
  - 20261224-one-command-install.md
  - 20261224-fedor-init.md
  - 20261224-tune-command.md
  - 20261224-cli-flags-and-help.md
  - 20261224-cli-for-agents-and-people.md
---

# CLI flags and help

## Goal

A person or an agent can perform every `fedor` action. The agent sets
parameters with flags and reads a JSON result. The person can still
answer a short dialogue at the terminal. Help lists the commands and
their parameters. The same contract applies to every command.

## Current state

Later on 2026-12-25, the shared parser, help, JSON result, exit codes, and
prompts were added for every command that exists. The notes below are older.

Checked on 2026-12-24 by reading the CLI files and the plans. The help
text was read from the source. No command was run.

- The previous dispatch command printed usage for itself.
  It listed the old commands, including `tick`, `merge`, and `daemon`.
  `--help` and `-h` showed that text. There was no per-command help.
- Some of those commands already accept `--json`, including `status` and
  `health`. The JSON shapes are not one shared result, and errors are
  thrown as text.
- The previous intake command printed its own usage and still named
  an old script path.
- The released inventory in
  [Settings and docs match](20261223-settings-and-docs-match.md) and
  `docs/user/commands.md` now name the flags. The current checkout still
  has only the old command-line help.
- [fedor init](20261224-fedor-init.md) asks which harness to use, whether
  to create a configuration, and whether to take CI. Those answers can
  also be flags. The command itself is not in the checkout yet.
- [One-command install](20261224-one-command-install.md) asks the same
  harness question when it connects an application.
- Agent instructions on the install and setup pages still tell the agent
  to relay prompts. They do not yet tell it to read a JSON result.

## Scope

Included: flags for every prompt, a shared JSON result, shared exit
codes, help for people and for agents, a convenient interactive mode,
non-interactive completion, and tests that keep the help, the JSON, and
the inventory together. These rules apply to every released command.

Left out: GitHub comments such as `/go`; storing settings in flags or in
environment variables; the old command-line entries that stage 7 removes.

## Design

The contracts are
[CLI flags and help](../decisions/20261224-cli-flags-and-help.md) and
[CLI for agents and people](../decisions/20261224-cli-for-agents-and-people.md).

### Rules for every command

These mechanics are the ones an agent can rely on without reading prose,
and a person can ignore when sitting at a terminal.

| Mechanic                          | Rule                                                                                                                                        |
| --------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------- |
| Flags                             | Every choice is a long flag. The same choice uses the same name on every command: `--instance`, `--harness`, `--json`, `--yes`, `--dry-run` |
| `--flag=value` and `--flag value` | Both forms are accepted                                                                                                                     |
| `--`                              | Ends flag parsing                                                                                                                           |
| Help                              | `fedor help`, `fedor --help`, `fedor <command> --help`, and `fedor help <command>`                                                          |
| Machine-readable help             | `fedor help --json` and `fedor <command> --help --json` list commands, flags, types, allowed values, and defaults                           |
| JSON result                       | `--json` prints one JSON object on stdout and nothing else on stdout                                                                        |
| Human result                      | Without `--json`, stdout is a short readable report                                                                                         |
| Diagnostics                       | Progress and warnings go to stderr, so stdout stays parseable                                                                               |
| No decoration when piped          | No color, no pager, no spinner, and no "press Enter" when stdout is not a terminal, and never with `--json`                                 |
| Idempotent re-run                 | A second identical run reports the current state and does not create a second instance or repeat a finished write                           |
| Check before write                | All flags and required checks run before the first write                                                                                    |
| `--dry-run`                       | Commands that write show what they would change and write nothing                                                                           |
| `--yes`                           | Confirms a destructive or irreversible write when the command cannot ask                                                                    |
| Secrets                           | Tokens and keys never appear in stdout, stderr, help, or JSON                                                                               |
| Next action                       | A stop names the flag to pass or the command to run next, in text and in JSON                                                               |

### Help

| Invocation                                     | Prints                                                                                      |
| ---------------------------------------------- | ------------------------------------------------------------------------------------------- |
| `fedor help`, `fedor --help`, `fedor -h`       | Every released command and one line about what it does                                      |
| `fedor help <command>`                         | The same text as `fedor <command> --help`                                                   |
| `fedor <command> --help`, `fedor <command> -h` | That command's parameters, what each does, the allowed values, the default, and one example |
| `fedor help --json`                            | The same inventory as JSON                                                                  |
| `fedor <command> --help --json`                | That command's parameters as JSON                                                           |

Help uses the released names. It does not list install scripts, previous
command-line entries, or a removed command. An unknown command or flag
exits with an error, names the closest known one, and says how to open
help.

### JSON result

Every command accepts `--json`. Success and failure use the same object:

```json
{
  "ok": true,
  "command": "init",
  "changed": ["instance", "setup-pr"],
  "result": {},
  "warnings": [],
  "next": "fedor status --instance example-app-7f3a2c --json",
  "error": null
}
```

- `ok` is true only when the command finished the requested action.
- `command` is the released command name.
- `changed` lists what this run wrote. An idempotent re-run uses an empty
  list.
- `result` holds the command's own data: instance name, readiness report,
  status, or the offer `fedor init` would have asked about.
- `warnings` holds non-fatal findings, such as other dispatchers already
  running.
- `next` is the next command to run, or null when nothing remains.
- `error` is null on success. On failure it names the code, the message,
  the missing flag when there is one, and the closest known name when a
  flag or command was misspelled.

With `--json`, a failure still prints this object on stdout and exits
non-zero. The agent reads `ok`, `error`, and `next`.

### Exit codes

| Code | Meaning                                                                                     |
| ---- | ------------------------------------------------------------------------------------------- |
| 0    | The requested action finished                                                               |
| 1    | The command ran and could not finish: missing `gh`, failed check, refused write             |
| 2    | Usage: unknown command or flag, missing required flag, bad value                            |
| 3    | A person must act: login, browser, device code, or a confirmation that `--yes` did not give |

### When a command asks

If the flags already answer every choice, the command does not prompt.
If a choice is missing and standard input is a terminal, the command
asks. If a choice is missing and standard input is not a terminal, or
`--json` is set, the command writes nothing, exits with code 2, and names
the missing flag.

`--json` never prompts. An agent that wants JSON passes the flags.

### Interactive mode for a person

At a terminal, without `--json`, the dialogue stays convenient:

- Ask one question at a time.
- Show the allowed answers and the default. Enter accepts the default.
- Do not ask when only one answer is legal. Use that answer and say so.
- Before a write, show a short summary of what will change.
- A destructive action asks for confirmation. `--yes` skips that question.
- `q` or an empty refusal cancels. Cancel writes nothing.
- After success, print what changed and the next command, ready to copy.

The person can ignore flags. The agent can ignore the dialogue.

### Flags for the choices already defined

`fedor init` accepts:

| Flag                       | Answers                                                                                               |
| -------------------------- | ----------------------------------------------------------------------------------------------------- |
| `--harness <name>`         | Which ready harness to use. Names: `cursor-cli`, `claude-code`, `codex`, `bb`                         |
| `--config ready`           | Take the configuration already in the repository. If that configuration is not ready, stop and say so |
| `--config from-repository` | Create the configuration from the repository's existing process                                       |
| `--config base`            | Create the base process                                                                               |
| `--config minimal`         | Use the explicit minimal path, without labels and without CI                                          |
| `--config refuse`          | Refuse the offered configuration and create no instance                                               |
| `--ci`                     | Take the repository's existing CI. If the repository has no CI, stop and say so                       |
| `--no-ci`                  | Leave the CI block off, including when the repository already has CI                                  |
| `--dry-run`                | Show the checks and the offer, and write nothing                                                      |
| `--json`                   | Print the shared JSON result                                                                          |

With one ready harness, `--harness` is optional. With several, a
non-interactive run needs `--harness`. A named harness that is not ready
is an error.

When `fedor init --json` stops because a choice is missing, `result`
includes the offer: ready harnesses, which configuration outcome applies,
and whether CI is present. The agent can show that offer to the person
and re-run with flags.

`fedor tune` accepts a flag for every choice setup already agrees with
the person: `--harness`, `--model`, `--max-slots`, and the Ingress and
notification choices. When `fedor tune` continues an unfinished
connection, it also accepts the `fedor init` configuration and CI flags.
A flag sets that value for this run and writes it through the same path
as the prompt. `fedor tune --help` lists those flags. `fedor tune`,
`fedor tune check`, `fedor status`, `fedor why`, and the other released
commands all accept `--json`.

`fedor remove` writes only after confirmation or `--yes`. `--dry-run`
shows what removal would do.

The one-command installer forwards these flags to `fedor init` when it
connects an application:

```bash
curl -fsSL https://github.com/hemantic/fedor-the-developer/releases/latest/download/install.sh | sh -s -- --harness cursor-cli --config base --json
```

Commands that already have flags, such as `fedor status --instance`,
`fedor autoupdate on --delay`, and `fedor update --to`, keep them. Help
lists those flags too.

A new prompt or a new command added later is incomplete until it has the
flags, the JSON result, the exit codes, a help line, and a row in
`docs/user/commands.md`. The fleet commands in
[Fleet commands](20261224-fleet-commands.md) follow the same rules,
including `--instance`, `--all`, `--yes`, `--dry-run`, and `--json`.

### Documentation

`docs/user/commands.md` describes the shared flags, `--json`, the exit
codes, and the interactive prompts. The install and setup pages tell an
agent to pass flags, to pass `--json`, and to read `ok`, `error`,
`result`, and `next`.

## Steps

- [x] Add the shared parser: long flags, `--flag=value`, `--`, unknown
      flags, and the shared `--json`, `--yes`, and `--dry-run`.
- [x] Add help for the command list and for each released command, in
      text and in JSON. Done for every command that exists.
      `update` and `autoupdate` do not exist yet.
- [x] Make every released command print the shared JSON result and use
      the shared exit codes. Done for every command that
      exists.
- [x] Add the interactive prompts: defaults, one question at a time,
      summary before write, confirmation, and cancel.
- [x] Add the `fedor init` flags above, and make a complete invocation
      skip the prompts.
- [x] Give `fedor tune` a flag for each parameter it asks about.
- [x] Forward installer flags to `fedor init`.
- [x] On a non-interactive run, exit with the missing flag instead of
      prompting.
- [x] List the flags, JSON result, and prompts in `docs/user/commands.md`,
      and update the agent blocks on the install and setup pages.
- [x] Test that help matches the inventory, that `--json` is parseable on
      success and failure, that a complete `fedor init` does not read the
      terminal, and that a missing flag on a non-interactive run changes
      nothing.

## Acceptance

- [x] `fedor help` lists every command in `docs/user/commands.md`.
- [x] `fedor help --json` lists the same commands and flags as the text
      help.
- [x] `fedor init --help` lists every `fedor init` flag and its allowed
      values.
- [x] Every released command accepts `--json` and prints one object with
      `ok`, `command`, `changed`, `result`, `warnings`, `next`, and
      `error`.
- [x] `fedor init --harness cursor-cli --config base --no-ci --json`
      connects a repository without prompting, and the JSON names the
      instance and the next command.
- [x] The same command with several ready harnesses and no `--harness`
      asks when a terminal is present, and with `--json` exits 2, writes
      nothing, and names `--harness`.
- [x] `fedor tune` can set each of its parameters with a flag and does
      not prompt when those flags are present.
- [x] `fedor remove --dry-run` writes nothing. `fedor remove` without a
      terminal and without `--yes` exits 3 and writes nothing.
- [x] The install command forwards flags to `fedor init`.
- [x] An unknown flag changes nothing and names the closest known flag.
- [x] A person at a terminal can finish `fedor init` from the prompts
      alone.
- [x] A test fails when a released command or flag is missing from help,
      or when a command's JSON result lacks a shared field.

## Progress

- 2026-12-24: Draft written from the operator's request that every command
  action have a flag and that help list commands and parameters. Work has
  not started. The plan stays `draft` until the operator approves it.
- 2026-12-24: The operator required a CLI that is convenient for an agent
  and still convenient for a person, documented and implemented, as a
  rule for every command. The plan now includes the JSON result, exit
  codes, machine-readable help, `--dry-run`, `--yes`, and the interactive
  prompt rules. The plan stays `draft`.
- 2026-12-24: The operator approved the plan. Work has not started.
- 2026-12-25: Work started.
  Its `requires` are not `done`. The operator asked on 2026-12-25 for a
  program that matches the user documentation, so this was built before
  them. The operator has not confirmed that order yet.
  Forwarding installer flags waits for the installer. Acceptance stays open
  until `land`, `update`, and `autoupdate` exist.
- 2026-12-26: `land` exists, with help, flags, and the JSON result. New flags:
  `--take-labels` and `--roles` for `init` and `tune`, and `--roles-to` for
  `remove`. Open: `update` and `autoupdate`, which belong to stage 10, and
  forwarding installer flags. The plan stays in progress.
- 2026-12-27: Done. `update` and `autoupdate` exist, and the installer passes its
  flags to `fedor init`. Every command was started with `--json` in an empty
  home: each printed one object with all shared fields. Tests compare help, the
  user page, and the calls in every document.
