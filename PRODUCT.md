# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Users

Primary visitor of the public landing page: a lead or founder of a small team who already gets code from agents. Work still stalls in chats, pull requests wait for a person, and the lead becomes the manual dispatcher between people, models, and the repository.

Their job on this page: understand what Fedor is, decide it can be trusted with the process, and go to install.

Other audiences named in the user docs (operators, agents given a URL) are not the primary landing audience for this surface.

## Product Purpose

Fedor is a local dispatcher for agent-driven work around GitHub. It can take work from a signal or a ready issue through to `main`: collect the problem, prepare a fix, resolve conflicts, wait for CI and review, and merge. Deploy after merge, if any, stays with the repository CI.

Success for the product: the team keeps GitHub as the board, agents get a queue, and the person keeps the decisions. Success for this landing page: the visitor understands the offer and starts install.

## Positioning

GitHub remains the board. Agents receive a queue. The person keeps the decisions. Fedor runs on a machine the operator controls and talks to the repository through `gh` and a chosen harness. Neighboring products that replace the tracker, hide the repository, or treat a chat as the process cannot truthfully copy this mechanism.

## Operating Context

- GitHub issues, labels, pull requests, CI, and comments are the coordination surface.
- The dispatcher runs on the operator's computer, a Mac that stays on, or a Linux VPS.
- A harness (Cursor CLI, Claude Code, Codex, or BB) is what edits code.
- Nearby systems already in use: Dependabot, Sentry, Aikido, Grafana.
- User documentation lives in `docs/user/`. The landing copy source for this request is `docs/user/README.md`.
- The current checkout does not yet ship install or `fedor init`. User docs describe the product specified by accepted decisions and approved plans.

## Capabilities and Constraints

Confirmed from user documentation and accepted decisions:

- Default behavior is cautious: a collected issue waits for a person, merge waits for the team, Dependabot is not rewritten unless handed over.
- Autonomous start, CI, and automatic merge are repository settings, not the starting default.
- Unfinished work is published only as a draft. A draft cannot be merged through the dispatcher.
- Commands reach the agent only from a person with write access.
- Work is saved to GitHub before a worktree is removed; if it cannot be saved, the copy stays.
- One machine may run several dispatcher services, each bound to one repository. Several machines may serve one repository. Shared truth stays on GitHub.
- Install is specified as one command. From an application checkout it also runs `fedor init`.
- Production, in this documentation, means the repository base branch, usually `main`.

Open for this landing request:

- The session deliverable is a design brief and direction only, with no page markup.
- Stack for a later build is undecided.

## Brand Commitments

- Product name: Fedor.
- Voice of the source copy: plain, specific, cautious about autonomy, no hype.
- The landing page uses `docs/user/README.md` as its text.
- Visual pin from the operator: minimalism, air, simple forms. The site will sit beside https://artkiselev.dev and should harmonize with it, without being required to share one visual style. The first direction hand (watch log, flight strips, instrument six-pack, ASCII, paper automata, category SaaS) was rejected.

## Evidence on Hand

- User documentation: `docs/user/README.md` and the linked pages (`install.md`, `setup.md`, `first-task.md`, `daily-example.md`, `faq.md`, and the rest of that set).
- System map: `README.md`, `docs/architecture.md`.
- No customer names, testimonials, benchmarks, pricing, screenshots of a shipped product UI, or logo files are on hand. Future work must not invent them.

## Product Principles

- GitHub stays the shared board; Fedor does not replace it with a separate tracker.
- The person remains the owner of merge until the repository explicitly decides otherwise.
- Unfinished work is never presented as finished.
- The dispatcher coordinates; the harness is what changes application code.
- Autonomy is a setting the repository turns on, not the first impression of the product.
