---
title: Engineer-facing description of Fedor
summary: Rewrite the README and add short design and security pages, so that an engineer understands what Fedor does, how it works, and where it stops without reading the whole repository.
status: in_progress
updated: 2026-12-28
requires: []
decisions:
  - 20261223-capability-and-default-behavior.md
  - 20261223-production-means-landing-on-main.md
  - 20261224-plans-are-the-specification-for-quint.md
  - 20261228-engineer-docs-in-english.md
---

# Engineer-facing description of Fedor

## Goal

An engineer who opens the repository can answer five questions from the README
alone: what this is, whether it fits them, how it works, what it may do to
their code and machine, and how to try it. Two linked pages let a skeptical
reader check the design and the trust model.

The readers are engineers and hobbyists who already run coding agents. They
want mechanisms, real output, and known limits. The founder or team lead
stays the reader of `docs/user/` and of the landing page.

## Current state

Checked on 2026-12-28 by reading the documents, running `dist/fedor --help`,
and looking at the GitHub repository.

- `README.md` opens with one paragraph and then a table of ten internal parts.
  The install command is not in it. There is no example of a run, no diagram
  of a ticket's path, no list of supported harnesses, and no license section.
- It says "Until a release exists", but 0.1.0, 0.1.1, and 0.1.2 are published
  and the address of `install.sh` answers. `docs/user/README.md` and
  `docs/user/commands.md` carried the same outdated statement.
- The README is in English and sends the reader to `docs/user/install.md`,
  which is in Russian.
- `docs/architecture.md` has 591 lines and is accurate reference material, but
  it goes part by part. No page follows one ticket from start to merge.
- The strongest engineering material is hard to find: atomic claims in git
  refs, landing of the exact commit that passed, the Quint model, and the
  honest list in [gaps](../gaps.md).
- No page gathers the trust model: what an agent can reach, who can command
  it, and what is not isolated.
- The GitHub repository has no description, topics, or homepage.
- Tests in `internal/cli/docs_test.go` already check calls, flags, paths, and
  links in all Markdown. `TestDocumentedSettingsAreValid` in
  `internal/config/docs_test.go` reads JSON examples only from `docs/user/`.

## What similar projects do

Sixteen READMEs were read on 2026-12-28, and nothing else of those projects.
Skipped: the contributor list of gh-aw, and the last lines of the Gas Town,
Paperclip, and Emdash files. Stars are rounded.

| Project                                                                     | Stars | Closeness to Fedor                        |
| --------------------------------------------------------------------------- | ----- | ----------------------------------------- |
| [Paperclip](https://github.com/paperclipai/paperclip)                       | 125k  | Control plane over many agents            |
| [OpenHands](https://github.com/OpenHands/OpenHands)                         | 97k   | Self-hosted control center for agents     |
| [Multica](https://github.com/multica-ai/multica)                            | 62k   | Daemon and issue board, own tracker       |
| [Vibe Kanban](https://github.com/BloopAI/vibe-kanban)                       | 29k   | Board and worktrees; closing down         |
| [Symphony](https://github.com/openai/symphony)                              | 29k   | Closest: watches a tracker, lands the PR  |
| [Ralph](https://github.com/snarktank/ralph)                                 | 23k   | Agent loop over a task list               |
| [SWE-agent](https://github.com/SWE-agent/SWE-agent)                         | 21k   | Issue to fix, research tool               |
| [Gas Town](https://github.com/gastownhall/gastown)                          | 19k   | Close: daemon, merge queue, recovery      |
| [Agent Orchestrator](https://github.com/OrchestratorInc/agent-orchestrator) | 16k   | Close: CI failures go back to the agent   |
| [Worktrunk](https://github.com/max-sixty/worktrunk)                         | 13k   | Worktree CLI; model of a README for a CLI |
| [Open SWE (Robin)](https://github.com/langchain-ai/open-swe)                | 11k   | Close: issue, PR, review, CI              |
| [Claude Code Action](https://github.com/anthropics/claude-code-action)      | 11k   | Agent on GitHub events                    |
| [Claude Squad](https://github.com/smtg-ai/claude-squad)                     | 9k    | Terminal manager of sessions              |
| [CCPM](https://github.com/automazeio/ccpm)                                  | 9k    | GitHub Issues as the shared state         |
| [Emdash](https://github.com/generalaction/emdash)                           | 6k    | Desktop app for parallel agents           |
| [GitHub Agentic Workflows](https://github.com/github/gh-aw)                 | 6k    | Agents inside GitHub Actions              |

Stars show attention, not that a README caused it. The practices below were
chosen because they answer a question of our reader.

### Take

| Practice                                            | Seen in                                 | Use in Fedor                                                           |
| --------------------------------------------------- | --------------------------------------- | ---------------------------------------------------------------------- |
| First sentence says what goes in and what comes out | Symphony, Agent Orchestrator, Worktrunk | Issues in, merged pull requests out, through the agent you already run |
| Real output next to the command                     | Worktrunk                               | A recorded ticket with `fedor status` and `fedor why`                  |
| "Fits when" and "probably not when"                 | Multica, Paperclip                      | Near the top; the second list comes from the accepted non-goals        |
| One small diagram of the loop                       | Open SWE, Gas Town                      | Mermaid diagram of one ticket, before any terminology                  |
| Names the hard parts and how each is solved         | Paperclip ("Why Paperclip is special")  | Table of guarantee, mechanism, proof, and limit                        |
| Explains why GitHub Issues hold the state           | CCPM                                    | Short section: no database, no second tracker                          |
| Safety section that also says what is not protected | Open SWE, gh-aw, OpenHands              | A summary in the README and a full security page                       |
| Maturity warning at the top                         | Symphony, Open SWE                      | "Early release", with a link to [gaps](../gaps.md)                     |
| Document table by the reader's question             | Multica, Agent Orchestrator             | "I want to…" table in place of a list of files                         |
| Install page that an agent can follow               | Paperclip, Agent Orchestrator, gh-aw    | Already exists; put it next to the one-line install                    |
| Table of supported agents with the command of each  | Multica                                 | Four harnesses, each marked as tried or not tried for real             |
| Says where data goes                                | Emdash, Multica, Agent Orchestrator     | One paragraph, after checking every outgoing call in the code          |

### Leave

- Metrics without a method, such as "3× faster". We have no measurements.
- Private vocabulary before the first example. Gas Town needs a glossary to
  read its overview. Fedor introduces only harness, instance, slot, and
  Ingress, each at the place where it is first needed.
- A README that is also the manual. Gas Town has 863 lines, Paperclip 619.
- Rows of badges, emoji headings, star charts, and long logo walls.
- Statements about named competitors. They age quickly, and only their READMEs
  were read. The README compares kinds of tools: session managers, agents
  inside CI, and hosted agents.

## Scope

Included: `README.md`, two new pages (how it works, security), a contributing
page, an index of `docs/`, one recorded example, outdated release statements,
and the text for the GitHub repository settings.

Left out: the landing page, a documentation site, translation of `docs/user/` ([issue 10](https://github.com/hemantic/fedor-the-developer/issues/10)),
a rewrite of `docs/architecture.md`, and any change in program behavior.

## Design

### Documents

| Document                | Question of the reader                       | Limit     |
| ----------------------- | -------------------------------------------- | --------- |
| `README.md`             | What is it, and should I try it?             | 200 lines |
| How it works (new)      | What happens to my ticket, and why trust it? | 250 lines |
| Security (new)          | What can it do to my code and machine?       | 150 lines |
| Contributing (new)      | How do I build it, and may I contribute?     | 100 lines |
| Index of `docs/` (new)  | Where is the answer to my question?          | 60 lines  |
| `docs/architecture.md`  | How exactly does each part behave?           | stays     |
| `docs/configuration.md` | Which setting does this?                     | stays     |

### README, in this order

1. **Name and one sentence.** Working text: "Fedor is a self-hosted dispatcher
   that takes GitHub issues to merged pull requests through the coding agent
   you already use."
2. **State of the project.** Early release, macOS and Linux, link to the gaps.
3. **The recorded example.** An issue gets `go`; the claim, the draft, CI, and
   the merge follow, with real output.
4. **Fits when, and probably not when.** Not for: Windows, repositories outside
   GitHub, pull requests from forks, GitHub's merge queue, or running a few
   agents by hand side by side.
5. **Install.** Requirements, one command, and what appears on the machine and
   in the repository. A second line for those who hand it to an agent.
6. **How it works.** One diagram and at most seven steps.
7. **What holds it together.** The table of guarantees, shortened.
8. **What it may do.** Defaults first, then what the repository can turn on:
   automatic start, automatic landing, collectors, Dependabot. The two are kept
   apart, as [Capability and default behavior](../decisions/20261223-capability-and-default-behavior.md)
   requires.
9. **Supported harnesses.** With the state of real trials.
10. **Security in short.** With a link to the page.
11. **Documents**, by question.
12. **Development.** Stays under this heading, because `AGENTS.md` links to it
    and names it as the home of the language and tools. The reasons and details
    move to the contributing page.
13. **License.**

The table of parts and the configuration layers leave the README. The first is
already in `docs/architecture.md`, the second in `docs/configuration.md`.

### How it works

The page follows one ticket. At every step it shows what a reader can inspect:
the label, the comment, the ref under `refs/fedor/`, the file in `.dispatch/`,
the worktree, and the pull request. Then it covers failure: CI is red, the
session dies, the machine sleeps, GitHub does not answer, two instances want
the same ticket. It ends with the choices an engineer will question: why GitHub
instead of a database, why polling, why agents run as outside programs, and why
one landing instance. Each answer links to its decision.

### Guarantees and their evidence

Every strong statement is published with its mechanism and its limit. This is
the starting list; the limit column must stay in the published text.

| Statement                                                                  | Mechanism                                                                                  | Limit to state                                                                                          |
| -------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------------------------- |
| Two instances do not own one ticket                                        | An atomic push to `refs/fedor/claims/` that expects the old value                          | Not tried on two real machines (G19)                                                                    |
| With the queue, the base branch moves to exactly the commit that CI passed | The queue joins the tasks, CI tests the result on `merge-queue`, and that commit is pushed | Needs CI on. A skipped or neutral check counts as passed                                                |
| With `landing.method: pull-request`, only the checked head is merged       | The merge request to GitHub names the expected head                                        | The merge commit itself was not tested. The base branch may have moved                                  |
| The dispatcher does not land unfinished work                               | Published only as a draft; drafts are refused                                              | A person, or an agent with `gh`, can still merge on GitHub                                              |
| Work is saved before a worktree is removed                                 | Uncommitted files are committed and pushed first; on failure the worktree stays            | Files that git ignores are not saved, and are removed with the worktree                                 |
| Strangers do not command the dispatcher                                    | Commands and edits count only from people with write access; an unknown answer waits       | The answer is cached for a while. The agent has `gh` and the network, and can read what strangers wrote |
| Waiting ends or calls a person                                             | One retry rule, then `blocked` or `needs-input`                                            | A real recovery was not seen (G23)                                                                      |
| The algorithm is modeled in Quint                                          | Ten modules with tests; `quint verify` on seven in CI                                      | Short traces and small bounds (G7). The model is checked, not the Go code                               |

Never write "formally verified" or "proven correct".

### Security

The page answers, in this order: which account acts on GitHub; who can start
and steer work; what `narrow` and `full` permissions mean for each harness;
what a worktree does not isolate; where keys are stored; what leaves the
machine and to whom; how a release is verified; and how to report a
vulnerability. It says plainly that a git worktree separates changes and is not
a sandbox: the agent runs as the operator's user, within the limits of its
harness. Each statement is checked in the code before it is written.

The check of the code on 2026-12-28 found these facts, which the page must
state:

- `narrow` is the default, and it means different things:

  | Harness     | `narrow`                                                         | `full`                    |
  | ----------- | ---------------------------------------------------------------- | ------------------------- |
  | Claude Code | Edits and every shell command allowed; Fedor turns on no sandbox | Permission checks skipped |
  | Codex       | Sandbox that writes in the workspace, with network               | No sandbox, no approvals  |
  | Cursor CLI  | Commands run in its sandbox                                      | Sandbox off               |
  | BB          | BB's mode `auto`                                                 | BB's mode `full`          |

- With Claude Code, `narrow` is therefore close to the full rights of the
  operator's user. The word must not suggest more.
- A session gets the environment of the service and the values of
  `secrets.env`. Collector and self-improvement sessions do not get the values
  of `secrets.env`.
- The agent acts on GitHub as the operator's account. A comment such as `/land`
  that it writes without its marker counts as the operator's. This is
  [accepted](../decisions/20261223-agents-may-write-to-github.md), and only
  instructions stand against it. Rules of the base branch on GitHub are the
  stronger protection.
- The dispatcher opens no network connection itself. It starts `gh`, `git`, and
  the harness, and it has no telemetry. Code and prompts go wherever the chosen
  harness sends them.
- Self-improvement is off by default. When on, it opens pull requests in the
  repository of Fedor, and only from an account that may push there.
- The program archive is verified with a GitHub attestation of the release
  workflow on `main`. The script `install.sh`, which does this, is itself
  trusted through HTTPS only.

### Contributing

The page says first that issues and pull requests from outside are not accepted
for now, and that vulnerabilities go through private reporting. The rest is
how to build, test, and read the code. The README repeats the first sentence.

### Style

- Plain words, short paragraphs, no hype, and no promise without a source.
- A default is called a default, and an option is called an option.
- Examples use `example-app` and do not link to a test repository. Output is copied from a real run, and only names
  and paths are changed.
- A number that the program knows is compared with the program by a test.

## Steps

- [x] Record the operator's answers about language, contributions, security
      reports, and the example in
      [Documentation is in English](../decisions/20261228-engineer-docs-in-english.md).
- [x] Remove the outdated release statements from `README.md`,
      `docs/user/README.md`, `docs/user/commands.md`, and `docs/user/capabilities.md`. This does not depend
      on the other steps.
- [x] Check the table of guarantees and the security statements against the
      code. Correct this plan where they differ.
- [ ] Take one ticket through a test repository with a released version. Keep
      the output, the refs, and the pull request as the source of the example.
- [ ] Write the how-it-works page, and link it from `docs/architecture.md`.
- [ ] Turn on private vulnerability reporting in the repository settings (the
      operator), then write the security page.
- [ ] Rewrite the README, and move the development details to the contributing
      page.
- [ ] Add the index of `docs/`. Update the "Where to edit" table and the list
      of documents in `AGENTS.md`. Extend `TestDocumentedSettingsAreValid` to
      the new pages.
- [ ] Propose the description and topics of the GitHub repository. The operator
      applies them.
- [ ] Give the README to an engineer who does not know Fedor, and correct what
      they misunderstood.

## Acceptance

- [ ] The first screen of the README on GitHub shows what goes in, what comes
      out, and the state of the project.
- [ ] The install command is within the first 80 lines, and its requirements
      stand before it.
- [ ] Every document is within its limit of lines.
- [ ] Every guarantee names its mechanism and its limit, and every limit agrees
      with [gaps](../gaps.md).
- [ ] No published text claims a measurement, user, or trial that did not
      happen.
- [ ] The example can be repeated with the released version, and the steps and
      states are the same.
- [ ] An English reader reaches a working first ticket without a page in another
      language.
- [ ] An engineer who does not know Fedor reads only the README and answers the
      five questions of the goal correctly. If they also land a ticket, G16 is
      updated.
- [ ] `make ci` passes, including the tests of links, calls, paths, and
      settings.

## Progress

- 2026-12-28: Draft written at the operator's request, from sixteen READMEs and
  the documents of this checkout.
- 2026-12-28: The operator answered the open questions. The plan waits for
  approval.
- 2026-12-28: The operator approved the plan, and work started. The outdated
  release statements are gone. The check of the code changed the guarantees
  about landing, saved work, and strangers, and added the facts for the security
  page.
- 2026-12-28: The operator chose this repository for the recorded ticket. It has
  no instance of Fedor yet; `fedor init --dry-run` shows what connecting it
  needs.
