# Agent instructions for fedor-the-developer

This repository is the dispatcher. It is not an application checkout. Work
here changes the control plane: service loop, slots, harness adapters, Ingress
collectors, configuration, and the documents that explain them.

## What this system is

Read [README.md](README.md) and [docs/architecture.md](docs/architecture.md)
before changing behavior or docs.

Keep these boundaries intact:

- GitHub is the coordination surface: issues, pull requests, CI, comments.
- The project tree belongs to the target repository. A dispatcher slot reaches
  that tree only through a harness.
- SDLC rules decide how tickets move, how pull requests carry work, and how
  conflicts are resolved. The dispatcher forms slots from those rules.
- The harness is the LLM wrapper (Cursor, BB, Claude Code, Coder, and others).
  Adapter choice is a property of the running dispatcher process, stored
  outside the project tree.
- Ingress brings new work in. GitHub issues are the default. Other sources
  are collectors that open or update issues.
- One machine may run many dispatcher services, each bound to one repository.

Do not reintroduce a single consumer application as the identity of this
repository. Examples use generic names such as `example-app`.

## Where to edit

| Change                     | Where                                                     |
| -------------------------- | --------------------------------------------------------- |
| Config defaults            | `defaults/`                                               |
| Operator skills            | `SKILL.md`, `skills/`                                     |
| Target-slot fallback rules | `defaults/prompts/base-agents.md`                         |
| System docs                | `README.md`, `AGENTS.md`, `docs/`                         |
| Plans                      | `docs/plans/`                                             |
| Decisions                  | `docs/decisions/`                                         |
| Formal model (Quint)       | `spec/quint/`                                             |
| Dispatcher sources         | `cmd/`, `internal/`                                       |
| Install command            | `install.sh`                                              |
| Releases                   | `cmd/release/`, `.github/workflows/release.yml`           |
| End-to-end tests           | `e2e/`                                                    |
| Dashboard page             | `dashboard/`, by its own [AGENTS.md](dashboard/AGENTS.md) |
| Dashboard server and data  | `internal/dashboard/`, `internal/cli/dashboard.go`        |

This checkout builds
`dist/fedor`. That program connects a repository with `fedor init`,
changes an instance with `fedor tune`, reports readiness with
`fedor tune check`, shows `fedor status`, `fedor why`, and the local page of
`fedor dashboard`, runs the loop as a login service or with
`fedor daemon run`, controls it with `pause`, `resume`, `start`, `stop`,
`enable`, `disable`, and `remove`, passes a task to a chat and back with
`handoff` and `release`, resets retries with `fedor retry`, and merges
finished work on `fedor land`. The Ingress collectors run as a second
service of an instance (`fedor tune --sources`). The machine follows the
releases by itself (`fedor autoupdate`) or on `fedor update`. `install.sh`
installs a release with one command.
Later dispatcher code is written from the documents, plans, decisions,
and Quint specs.

Project SDLC for a consumer app lives in that app's repository: its
`AGENTS.md`, labels, CI, and process skills. Do not copy those files into
this repository.

## Plans and decisions

Plans live in `docs/plans/`, and decisions in `docs/decisions/`. Each is one
file named `<yyyymmdd>-<title>.md`. Before writing one, read the format in
[docs/plans/README.md](docs/plans/README.md) or
[docs/decisions/README.md](docs/decisions/README.md).

Before you plan work or change behavior, list what already exists, then read
the files that touch your task:

```bash
grep -E '^(summary|status):' docs/decisions/2*.md docs/plans/2*.md
```

### Follow decisions

- An `accepted` decision is binding. Follow it even if you would have chosen
  otherwise.
- Existing code may not follow a decision yet. The decision wins: do not copy
  the old pattern into new code.
- If the task conflicts with an accepted decision, stop before that part and
  tell the operator which decision it conflicts with. In a slot, finish with
  `needs_input`.
- `proposed`, `rejected`, and `superseded` decisions are not binding. Do not
  build on a proposed one as if it were settled.

### Record decisions

- Record a choice when it limits later work: a boundary between parts, a
  contract or stored format, product behavior, a dependency, or a rejected
  approach that someone is likely to suggest again. Leave out choices that are
  local to one change.
- When the operator makes such a choice in conversation, record it as
  `accepted` in the same session. When the choice is yours, record it as
  `proposed` and ask.
- Do not rewrite the meaning of an accepted decision. To change it, write a new
  one with `supersedes`, and once the operator accepts it, mark the old one
  `superseded` with `superseded_by`.

### Work from plans

- Write a plan for work that takes several pull requests or sessions, or when
  the operator asks for one. A small fix does not need a plan.
- Start only when the plan is `approved`, every plan in `requires` is `done`,
  and every decision in `decisions` is `accepted`. Otherwise tell the operator
  what is missing.
- Only the operator approves or drops a plan. A request to write or edit a plan
  is not approval to carry it out.
- Set `in_progress` when work starts. Update the steps, `Progress`, and
  `updated` in the same pull request as the work they describe.
- A plan with a `## Model` section is the specification for the Quint
  model. A change to the behavior it describes updates that section in the
  same pull request. Do not take model state or actions from the code.
- Set `done` only after checking every acceptance criterion. If something was
  left out, say so in the plan.
- If the work shows that the plan is wrong, update the plan before continuing.
  If its goal or scope changes, ask the operator first.
- An umbrella plan is carried out through the plans that name it in `part_of`.
  Do not implement a stage directly from the umbrella plan.
- Issues created from a plan link to it, and the plan links back to them.

Writing plans and decisions in the main checkout is fine when the operator
asks. Implementation still follows the next section.

## Main checkout and worktrees

This repository may itself be dispatched. When you are in the main checkout
on the default branch, do not start implementing a new product request in
place. File or update a GitHub issue and let a slot take it, unless the
operator explicitly asked to start that issue now.

When you are inside a linked worktree with `.dispatch/slot.json`, follow
`skills/issue-worker`. Stay in that worktree. Do not open a second issue for
the same request.

## Quality gates

These rules apply to this repository only. A consumer slot still runs that
repository's own commands.

- Format Go, JSON, Markdown, and YAML with the formatter named in
  [README.md](README.md#development). The linter does not own layout.
- Lint with complexity at most 15, and handle every state in a switch.
- Keep sources typed. Build `dist/fedor` before start and before end-to-end
  tests. Do not run the sources as the program.
- Unit tests live next to the code. A new exported function lands with tests
  in the same change.
- Statement coverage must not fall below `coverage.baseline`. CI checks that.
  The pre-commit hook does not.
- After `make hooks`, a commit must pass format check, lint, build, and unit
  tests.
- `make ci` is the local equivalent of the GitHub workflow.
- The dashboard page has principles and gates of its own in
  [dashboard/AGENTS.md](dashboard/AGENTS.md). Run `make dashboard` after a
  change to the page, its server, or its snapshot.
- CI does not check the formal model. After a change to `spec/quint/`, run
  `make model` and report the result.

## Implementation rules

- Use the language and tools named in the Development section of
  [README.md](README.md#development). Do not name them in plans or decisions.
- Keep the dispatcher harness-agnostic. A new harness is an adapter, not a
  rewrite of the slot state machine.
- Keep Ingress collectors behind dispatcher settings. Do not hardcode a
  consumer org, project, alert catalog, or health URL. Name no tool of a
  stack in code, prompts, skills, or defaults; a test looks for them.
- The dispatcher process may call GitHub. It reaches every other system only
  through a harness session, and keeps no MCP client. It still must not edit
  application source as a substitute for a harness session.
- Match existing module style. Prefer the current config fragments over new
  environment-only switches.

## Docs and agent instructions

When behavior changes, update the docs that operators and slot agents read:

- `README.md` for the system map
- `docs/architecture.md` for how each part is used
- `docs/configuration.md` for settings
- `skills/dispatch-loop`, `skills/ingress-loop`, `skills/issue-worker`
- `defaults/prompts/base-agents.md` for target slots with no `AGENTS.md`

Write those files so a reader can tell which part of the system a setting
belongs to: repository, project tree, SDLC, harness, MCP, Ingress, dispatcher
settings, service, slot, or machine.
