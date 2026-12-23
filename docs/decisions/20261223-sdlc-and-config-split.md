---
title: How SDLC.md and .fedor/ divide the process
summary: SDLC.md holds what needs understanding, .fedor/process.json holds the same process as bare values, and only labels, the base branch, and CI names may appear in both.
status: accepted
kind: architecture
updated: 2026-12-23
---

# How SDLC.md and .fedor/ divide the process

## Context

[Settings layers](20261222-settings-layers.md) makes `SDLC.md` the source and
`.fedor/` its compiled form, with as little repetition as possible. The operator
asked for rules that divide them, and accepted these on 2026-12-23.

## Decision

### Where something goes

Go through the questions in order and stop at the first "yes".

1. **Does it depend on the machine, the load, or the harness?** The instance. This
   includes every timeout, retry count, and limit on the amount of work.
2. **Does an agent or a person have to understand or judge it?** `SDLC.md`:
   meaning, reasons, conditions, exceptions, and who decides.
3. **Does the dispatcher's code read it?** `.fedor/`, as a bare value. A key that
   no code reads is not allowed.

When an agent and the code need the same thing, the name appears in both places,
and what it means appears only in `SDLC.md`. The permitted repetition is: label
names, the base branch, and the names of the CI workflow and job.

| Topic              | `SDLC.md`                                               | `.fedor/`                                      | Instance                |
| ------------------ | ------------------------------------------------------- | ---------------------------------------------- | ----------------------- |
| Labels             | What each one means, who sets it, and when              | Which name fills which role                    |                         |
| CI                 | What it proves, and what to do when it fails            | On or off, and the workflow and job names      | How long to wait        |
| Pull requests      | What to describe, how to link the ticket, when to split | Base branch                                    |                         |
| Review and landing | Who approves, and what may land without a person        | Landing method, and whether a review is needed | Which model reviews     |
| Tests and linters  | Which ones to run for which change                      | Commands that the dispatcher runs itself       | How long they may run   |
| Failed work        | When to ask a person instead of trying again            |                                                | Number of retries       |
| New work           | Which signals deserve a ticket, and why                 | Where they come from, and the thresholds       | Whether to collect them |

### Files in `.fedor/`

| File           | Holds                                                   | How it is checked                      |
| -------------- | ------------------------------------------------------- | -------------------------------------- |
| `process.json` | `SDLC.md` in compiled form                              | Compared with `SDLC.md`                |
| `project.json` | Commands and the list of instruction files              | The commands run, and the files exist  |
| `ingress.json` | Addresses and thresholds of Sentry, Grafana, and others | The source answers, if it is collected |

### Example

`SDLC.md`:

```markdown
## Tickets

A ticket is ready for work when it has the `ready-for-dev` label. Only a
maintainer adds it. If the task changes prices or access rights, also add
`needs-plan`: the agent then describes its approach and waits for an answer.

## Pull requests

Branch from `develop`. One pull request solves one ticket. The `Tests` workflow
must pass. If a check fails for a reason that has nothing to do with the change,
say so in the pull request and do not fix it there.
```

`.fedor/process.json`:

```json
{
  "baseBranch": "develop",
  "labels": { "go": "ready-for-dev", "planRequired": "needs-plan" },
  "ci": { "enabled": true, "workflow": "Tests", "job": "test" }
}
```

Who adds `ready-for-dev`, when a plan is needed, and what to do about an unrelated
failure stay only in `SDLC.md`. If someone changes the text to "branch from
`main`", the check reports that sentence next to `baseBranch: develop`.

### Other limits

- `.fedor/` can never set the harness, its permissions, program paths, or
  secrets. Otherwise a pull request could change access to the operator's machine.
- A setting in the wrong layer is an error. No layer overrides another.
- The dispatcher reads both from the base branch, so work in a slot cannot change
  the rules it runs under. GitHub's default branch is used to find `.fedor/`, and
  `baseBranch` says where work goes.

### Checking the match

1. **By script, at start and on each heartbeat.** `.fedor/` is valid, and the
   labels and base branch exist on GitHub.
2. **By script, when either file changes.** The names in `process.json` also appear
   in `SDLC.md`.
3. **By an agent, once when either file changes.** A read-only session compares
   the meaning of `SDLC.md` and `process.json`. For each mismatch it gives the
   sentence, the setting, its value, and the expected value. It also lists rules in
   `SDLC.md` that the dispatcher cannot carry out.

The result is saved in the instance with a hash of both files, so an unchanged
pair is never checked twice. No heartbeat waits for an LLM.

During setup, a mismatch must be resolved before the service starts. What a running
service does is settled in [Settings layers](20261222-settings-layers.md). If
`.fedor/` is invalid, the last valid version stays in use.

## Alternatives

- Letting `SDLC.md` hold a structured header with the values. One file would then
  serve two readers, and free form would be lost.
- Storing the hash in `.fedor/`. Every wording fix in `SDLC.md` would then need a
  configuration commit too.
- Keeping today's file names. `state-machine.json` mixes labels, commands, and
  timeouts, which now belong to different places.

## Consequences

- Turning `SDLC.md` into `process.json` needs an agent, during setup or after a
  change. The operator reviews the result as an ordinary pull request.
- The default `SDLC.md` and default settings in this repository are a pair and
  must pass the same check.
- The place of every existing setting is listed in the
  [setup plan](../plans/20261222-settings-layers-and-setup.md#where-each-existing-setting-goes).
