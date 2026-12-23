---
title: One command and strict settings
summary: Everything is done through the command fedor, settings and keys live only in files and never in environment variables, and an unknown or wrong setting is an error.
status: accepted
kind: product
updated: 2026-12-23
---

# One command and strict settings

## Context

The dispatcher is started through `make` with `REPO` and `PROFILE`, and through two
`cli.js` files. About fifty environment variables repeat or override settings from files. A
misspelled setting is dropped without a word. The operator settled these points on
2026-12-23.

## Decision

1. **One command.** `fedor` is the only entry point, for example `fedor status` or
   `fedor land 12`. The instance follows from the current directory or from `--instance`.
   When neither gives exactly one, the command changes nothing and says why.
2. **Errors in settings.** An unknown name or a wrong value keeps a service from starting.
   If it appears while the service runs, the last valid settings stay in use, and the
   operator is told.
3. **No environment variables.** The dispatcher reads neither settings nor keys from its
   environment. Settings and keys are in files, a choice for one run is an option of the
   command, and tests pass their values directly.
4. **One name.** Bringing in new work is called Ingress everywhere, not Intake.
5. **Skills.** `npx skills` is the documented way to get the skills. APM is dropped.
   The first-install path was replaced by
   [Minimal self-contained runtime](20261223-minimal-self-contained-runtime.md).
6. **Metrics.** The file for Prometheus stays and is documented. Collecting it and
   dashboards are left to the operator.

## Alternatives

- Keeping variables for keys, for choosing an instance, and for tests. The operator
  preferred to have none.
- A warning for unknown settings. A setting without effect is then found only when
  something goes wrong.

## Consequences

- The dispatcher still sets variables for the programs that it starts, such as the
  harness's key and the ports of a dev server. Those programs also use the usual variables
  of the system, such as `PATH`.
- The unit of a service names its instance as an option.
- An update of the dispatcher that renames a setting has to change the files as well,
  because an old name would stop the service.
- `make`, `scripts/dispatch-launch.sh`, `PROFILE`, both `cli.js` files, and every
  `process.env` that reads a setting do not follow this yet.
