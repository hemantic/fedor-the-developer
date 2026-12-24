---
title: Collecting work through the harness
summary: Collectors reach outside systems only through a harness session, run as a separate service on macOS and Linux, and open issues that a person starts unless the repository allows automatic start for that source.
status: accepted
kind: architecture
updated: 2026-12-23
---

# Collecting work through the harness

## Context

Collectors turn problems from Sentry, Grafana, and Aikido into issues. Today their service
connects to the MCP servers itself, with the servers and the login taken from Cursor's
files, or uses REST tokens. It runs only on macOS. Its tickets start work at once. The
operator settled these points on 2026-12-23.

## Decision

1. **Access through the harness.** A collector asks an outside system by starting a
   session of the instance's harness, which has its own servers and logins. The
   dispatcher keeps no list of MCP servers, no tokens for these systems, and does not read
   the harness's files.
2. **A session reads, a script decides.** The session returns a list of problems in a
   fixed form. The script checks it, drops duplicates, applies the limits, and opens the
   issues.
3. **A person starts the work.** A collected issue is created without the start label. A
   repository can allow automatic start for each source.
4. **A separate service.** Collectors run in their own service, next to the dispatcher's,
   under launchd and systemd.
5. **Improving a project's process.** The dispatcher opens an issue without the start
   label instead of starting an agent in the operator's checkout. It is off by default.

## Alternatives

- A list of servers and tokens in the instance. The operator declined it: access belongs
  to the harness.
- Running collectors inside the dispatcher's service. The operator prefers separate
  services.
- Starting collected work at once. The operator does not see it as a serious risk while a
  person decides what is merged, but agreed to the start label.

## Consequences

- Every check costs a short session, with its tokens and a place in the machine's limit.
  Checks have to be rarer than the five minutes of today.
- A collector works only with a harness that can reach the system without a person. An
  expired login has to be reported, not taken for "no problems".
- A session can read text that strangers wrote. It gets no access to the project's code.
- The previous collectors still reached some sources directly, with one
  harness login and REST fallbacks. They do not follow this yet. `AGENTS.md` says that the dispatcher process may
  call MCP, and `docs/architecture.md` describes collectors that call servers by name.
  Both have to change with the code.
