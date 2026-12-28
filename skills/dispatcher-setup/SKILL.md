---
name: dispatcher-setup
description: >-
  Connect a repository to Fedor, check readiness, and change an instance.
  Use when running fedor init, fedor tune, or fedor tune check, or when a
  setup stopped halfway.
---

# Dispatcher setup

`fedor init` connects the repository of the current checkout. `fedor tune`
continues an unfinished setup or changes an instance. Read `ok`, `error`,
`warnings`, `result`, and `next` from `--json`. Exit code 2 names a missing
flag, and code 3 needs a person.

[The install page](../../docs/user/install.md) installs Fedor with one command
and then runs `fedor init`.

## Connect a repository

1. Go to the main checkout of the application, not to a linked worktree.
2. Look first. This writes nothing:

   ```bash
   fedor init --dry-run --json
   ```

   When it says that a service of the earlier dispatcher serves this
   repository, show the person the printed command. Stopping that service is
   their decision.

3. When `gh` or the harness is not ready, help the person install it and log
   in. A login in a browser or with a device code is theirs to finish.
4. Ask the person which harness to use when several are ready, and which
   configuration to take. Do not choose for them. Setup writes to their
   GitHub repository: it creates missing labels and opens a pull request.
5. Run it with their answers:

   ```bash
   fedor init --harness cursor-cli --config base --no-ci --json
   ```

| `--config`        | Result                                                   |
| ----------------- | -------------------------------------------------------- |
| `ready`           | Take the `SDLC.md` and `.fedor/` that the repository has |
| `from-repository` | Write them from existing names, documents, and CI        |
| `base`            | Write the base process                                   |
| `minimal`         | No labels, no CI, no files; `/go` starts each ticket     |
| `refuse`          | Record the refusal and create nothing                    |

6. Give the person the link from `result.setup.pullRequestUrl`. Ask them to
   check the files, add missing rules to `SDLC.md` and the commands to
   `.fedor/project.json`, and merge it. Claiming turns on after the merge. Do not write `SDLC.md` or `.fedor/` by hand.

An interrupted setup continues with `fedor tune` and creates nothing twice.

## Add another instance

When the repository already has an instance, `fedor init --json` changes
nothing and names it. Add another one only when the person wants that. Ask
which ticket labels it takes, and whether a role moves to it: `general` takes
every other ticket, `landing` merges for all, `ingress` collects signals.

```bash
fedor init --take-labels docs --json
```

Setup creates missing labels. `none` makes an instance that takes tickets only
by `/transfer` or by a role.

## Check and change

- `fedor tune check` reports required and desirable items, the comparison of
  `SDLC.md` with `.fedor/`, labels, the base branch, CI, and the base branch
  rules. It starts no agent.
- `fedor tune --undo` takes back the last change of the settings, also one that
  self-heal made.
- `fedor tune` takes `--harness`, `--model`, `--max-slots`,
  `--take-labels`, `--roles`, and `--permissions`. `--roles` takes a role
  from another instance, so ask first. Give `full` permissions only when the person asked.
- A new harness, model, or permissions take effect only after one short trial
  session. `fedor init` runs the same trial. When it fails, the message says
  what the harness answered.
- `fedor status` shows the service, claiming, tasks, and problems.
- `fedor remove` removes an instance that has no tasks. Its roles go to the
  only other active instance, or to the one in `--roles-to`.

Settings live in files only. Unknown settings are errors. The dispatcher
reads no settings from the environment.
